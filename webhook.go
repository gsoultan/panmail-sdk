package panmail

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Headers the gateway sets on a webhook delivery.
const (
	// WebhookSignatureHeader carries the HMAC, prefixed with the algorithm so
	// a future scheme can be introduced without a receiver having to guess
	// which one it is looking at.
	WebhookSignatureHeader = "X-Panmail-Signature"

	// WebhookTimestampHeader is the second half of what is signed. Without it
	// a notification captured once could be replayed forever against the same
	// signature.
	WebhookTimestampHeader = "X-Panmail-Timestamp"

	// WebhookEventHeader lets a receiver route without parsing the body. The
	// value is a TriggerEvent — the gateway's WebhookTriggerEvent enum name
	// verbatim, because it dispatches with event.String().
	WebhookEventHeader = "X-Panmail-Event"

	// WebhookDeliveryHeader is stable across retries of the same notification,
	// which is what lets a receiver make its own handling idempotent. The
	// gateway retries, so a handler that is not idempotent will act twice.
	WebhookDeliveryHeader = "X-Panmail-Delivery"
)

// DefaultWebhookTolerance is how far a delivery's timestamp may be from now.
//
// It exists because clocks disagree, not because old notifications are
// acceptable: the window is what stops a captured request being replayed
// tomorrow, so wider is weaker.
const DefaultWebhookTolerance = 5 * time.Minute

// ErrWebhookUnsigned reports a delivery that carried no signature at all.
//
// The gateway sends a subscription with no secret unsigned rather than not
// sending it, so this is a real thing that arrives at a real endpoint — and
// accepting it would make verification decorative. Set a secret on the
// subscription.
var ErrWebhookUnsigned = errors.New("panmail: the webhook carried no signature")

// WebhookError reports a delivery that could not be trusted.
//
// There is one type rather than several because there is one thing to do about
// it: refuse the request. The message says which check failed, for the log.
type WebhookError struct {
	Reason string
}

func (e *WebhookError) Error() string {
	return "panmail: the webhook could not be verified: " + e.Reason
}

// WebhookEvent is a verified delivery.
type WebhookEvent struct {
	// Event is why the webhook fired, e.g. TriggerEventMailBounced.
	Event TriggerEvent

	// TenantID is the tenant the event belongs to. Worth checking against the
	// tenant you expected, since one endpoint can serve several.
	TenantID string

	// Timestamp is when the gateway sent it.
	Timestamp time.Time

	// DeliveryID is stable across retries. Store it and ignore a repeat.
	DeliveryID string

	// Data is the event-specific payload as it arrived. ParseWebhook decodes
	// it by Event; an event this version has no type for is only here.
	Data json.RawMessage
}

// WebhookOption configures VerifyWebhook.
type WebhookOption func(*webhookOptions)

type webhookOptions struct {
	tolerance time.Duration
	now       func() time.Time
}

// WithWebhookTolerance widens or narrows the window a timestamp may fall in.
//
// Narrower is stronger. The default is DefaultWebhookTolerance.
func WithWebhookTolerance(d time.Duration) WebhookOption {
	return func(o *webhookOptions) { o.tolerance = d }
}

// VerifyWebhook checks that a delivery came from the gateway, and returns it.
//
// body must be the bytes as they arrived. Re-serialising a decoded payload
// will not verify: the signature covers what was sent, down to key order and
// whitespace, so read the raw body first and parse afterwards.
//
//	body, err := io.ReadAll(r.Body)
//	if err != nil {
//		http.Error(w, "", http.StatusBadRequest)
//		return
//	}
//	event, err := panmail.VerifyWebhook(secret, r.Header, body)
//	if err != nil {
//		http.Error(w, "", http.StatusUnauthorized)
//		return
//	}
//
// An error means the request is not known to have come from the gateway.
// There is nothing to salvage from one: do not act on the payload, and do not
// echo the reason back to the caller.
func VerifyWebhook(secret string, header http.Header, body []byte, opts ...WebhookOption) (*WebhookEvent, error) {
	if secret == "" {
		return nil, &WebhookError{Reason: "no signing secret was supplied"}
	}
	return verifyWebhook(resolveWebhookOptions(opts), newWebhookMAC(secret), header, body)
}

// WebhookVerifier verifies deliveries signed with one secret. It is
// VerifyWebhook and ParseWebhook for a receiver that handles many: the keyed
// HMAC and its scratch are reused across calls instead of rebuilt for each,
// which leaves a verification three allocations — decoding the envelope and
// the event returned — where VerifyWebhook makes thirteen. Safe for
// concurrent use.
type WebhookVerifier struct {
	opts webhookOptions
	macs sync.Pool
}

// NewWebhookVerifier returns a verifier for secret. The options are those of
// VerifyWebhook. An empty secret is refused by every call, as VerifyWebhook
// refuses it.
func NewWebhookVerifier(secret string, opts ...WebhookOption) *WebhookVerifier {
	v := &WebhookVerifier{opts: resolveWebhookOptions(opts)}
	if secret != "" {
		v.macs.New = func() any { return newWebhookMAC(secret) }
	}
	return v
}

// Verify is VerifyWebhook with this verifier's secret and options.
func (v *WebhookVerifier) Verify(header http.Header, body []byte) (*WebhookEvent, error) {
	if v.macs.New == nil {
		return nil, &WebhookError{Reason: "no signing secret was supplied"}
	}
	mac := v.macs.Get().(*webhookMAC)
	defer v.macs.Put(mac)
	return verifyWebhook(v.opts, mac, header, body)
}

// Parse is ParseWebhook with this verifier's secret and options.
func (v *WebhookVerifier) Parse(header http.Header, body []byte) (*ParsedWebhook, error) {
	event, err := v.Verify(header, body)
	if err != nil {
		return nil, err
	}
	return parseVerified(event)
}

func resolveWebhookOptions(opts []WebhookOption) webhookOptions {
	resolved := webhookOptions{tolerance: DefaultWebhookTolerance, now: time.Now}
	for _, opt := range opts {
		opt(&resolved)
	}
	if resolved.tolerance <= 0 {
		resolved.tolerance = DefaultWebhookTolerance
	}
	return resolved
}

func verifyWebhook(resolved webhookOptions, mac *webhookMAC, header http.Header, body []byte) (*WebhookEvent, error) {
	signature := header.Get(WebhookSignatureHeader)
	rawTimestamp := header.Get(WebhookTimestampHeader)
	if signature == "" || rawTimestamp == "" {
		return nil, ErrWebhookUnsigned
	}

	seconds, err := strconv.ParseInt(strings.TrimSpace(rawTimestamp), 10, 64)
	if err != nil {
		return nil, &WebhookError{Reason: fmt.Sprintf("the timestamp %q is not a number", rawTimestamp)}
	}
	sent := time.Unix(seconds, 0)

	// Both directions: a timestamp far in the future is as much a sign of
	// something wrong as one far in the past, and only checking the past would
	// let a forged future timestamp keep a capture valid indefinitely.
	if drift := resolved.now().Sub(sent); drift > resolved.tolerance || drift < -resolved.tolerance {
		return nil, &WebhookError{Reason: fmt.Sprintf(
			"the timestamp is %s away from now, outside the %s tolerance", drift.Round(time.Second), resolved.tolerance)}
	}

	if !constantTimeEqual(mac.sign(seconds, body), signature) {
		return nil, &WebhookError{Reason: "the signature does not match the body"}
	}

	var envelope webhookEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		// The signature already matched, so this is the gateway sending
		// something this version does not understand rather than an attack.
		return nil, &WebhookError{Reason: fmt.Sprintf("the body is signed but not a webhook envelope: %v", err)}
	}

	event := envelope.Event
	if event == "" {
		event = header.Get(WebhookEventHeader)
	}

	return &WebhookEvent{
		Event:      TriggerEvent(event),
		TenantID:   envelope.TenantID,
		Timestamp:  sent,
		DeliveryID: header.Get(WebhookDeliveryHeader),
		Data:       envelope.Data,
	}, nil
}

// webhookEnvelope is the body the gateway signs.
type webhookEnvelope struct {
	Event     string          `json:"event"`
	TenantID  string          `json:"tenant_id"`
	Timestamp int64           `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// signWebhook is the gateway's scheme: the timestamp, a dot, then the body,
// under HMAC-SHA256, hex encoded and prefixed with the algorithm.
func signWebhook(secret string, timestamp int64, body []byte) string {
	return string(newWebhookMAC(secret).sign(timestamp, body))
}

const (
	webhookSignaturePrefix = "sha256="
	webhookSignatureLen    = len(webhookSignaturePrefix) + 2*sha256.Size
)

// webhookMAC is an HMAC keyed with one secret, with the buffers signing
// writes through. The buffers are fields rather than locals because anything
// handed to a hash.Hash escapes to the heap; here they come with the struct.
type webhookMAC struct {
	h       hash.Hash
	scratch [24]byte
	sum     [sha256.Size]byte
	out     [webhookSignatureLen]byte
}

func newWebhookMAC(secret string) *webhookMAC {
	m := &webhookMAC{h: hmac.New(sha256.New, []byte(secret))}
	copy(m.out[:], webhookSignaturePrefix)
	return m
}

// sign returns signWebhook's value in m's own buffer, valid until the next
// call.
func (m *webhookMAC) sign(timestamp int64, body []byte) []byte {
	m.h.Reset()
	// hash.Hash.Write never returns an error, which is why nothing here checks
	// for one.
	m.h.Write(append(strconv.AppendInt(m.scratch[:0], timestamp, 10), '.'))
	m.h.Write(body)
	hex.Encode(m.out[len(webhookSignaturePrefix):], m.h.Sum(m.sum[:0]))
	return m.out[:]
}

// constantTimeEqual is hmac.Equal for a byte slice and a string, without
// converting the string. It does not return early on the first differing
// byte, so the time it takes does not leak how much of a guess was right.
// Only the length is compared openly, as hmac.Equal does too: the length of a
// signature is public.
func constantTimeEqual(want []byte, got string) bool {
	if len(want) != len(got) {
		return false
	}
	var diff byte
	for i := range want {
		diff |= want[i] ^ got[i]
	}
	return diff == 0
}
