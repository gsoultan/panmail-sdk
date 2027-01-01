package panmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The Connect routes for the three PushService procedures a sender needs. The
// rest of the service — providers, the report, invalid tokens, retries — is
// the console's, and a sending key is not meant to reach it.
const (
	sendPushProcedure       = "/panmail.v1.PushService/SendPush"
	validatePushProcedure   = "/panmail.v1.PushService/ValidatePush"
	getPushMessageProcedure = "/panmail.v1.PushService/GetPushMessage"
)

// maxPushIdempotencyKeyLength is the gateway's bound on a push key, in bytes.
// It is not the mail send's: the push tables keep the key in an indexed
// column of their own.
const maxPushIdempotencyKeyLength = 200

var (
	sendPushCall       = call{procedure: sendPushProcedure, what: "the push", classify: classifyPush}
	validatePushCall   = call{procedure: validatePushProcedure, what: "validating the push", classify: classify}
	getPushMessageCall = call{procedure: getPushMessageProcedure, what: "reading the push", classify: classify}
)

// ErrNoPushIdempotencyKey reports a push without an idempotency key. The
// gateway requires one on every push, so it is refused here rather than sent.
var ErrNoPushIdempotencyKey = errors.New("panmail: a push needs an idempotency key")

// ErrNoPushMessageID reports a read of a push that named no message.
var ErrNoPushMessageID = errors.New("panmail: a push message id is required")

// PushPlatform is what a device token is for. The values are the gateway's
// enum names, as a push response carries them; a push webhook's short form
// (ANDROID) is turned into the same names.
type PushPlatform string

const (
	PushPlatformAndroid PushPlatform = "PUSH_PLATFORM_ANDROID"
	PushPlatformIOS     PushPlatform = "PUSH_PLATFORM_IOS"
	PushPlatformWeb     PushPlatform = "PUSH_PLATFORM_WEB"

	// PushPlatformUnspecified is a token whose platform the sender did not
	// say, and a topic or condition, which have none.
	PushPlatformUnspecified PushPlatform = "PUSH_PLATFORM_UNSPECIFIED"
)

// PushOutcome is what became of one push to one target.
type PushOutcome string

const (
	// PushOutcomeQueued is every new delivery: SendPush returns before FCM
	// is called.
	PushOutcomeQueued PushOutcome = "PUSH_OUTCOME_QUEUED"

	// PushOutcomeAccepted is FCM taking the push. It is not the device
	// showing it: FCM reports nothing further.
	PushOutcomeAccepted PushOutcome = "PUSH_OUTCOME_ACCEPTED"

	// PushOutcomeRetrying is a temporary failure; the gateway tries again at
	// PushDelivery.NextAttemptAt.
	PushOutcomeRetrying PushOutcome = "PUSH_OUTCOME_RETRYING"

	// PushOutcomeInvalidToken is a dead device token. Delete it: the gateway
	// will not send to it again.
	PushOutcomeInvalidToken PushOutcome = "PUSH_OUTCOME_INVALID_TOKEN"

	// PushOutcomeRejected is FCM refusing the message itself, which no retry
	// fixes. PushOutcomeFailed is the retries running out, and
	// PushOutcomeProviderError the provider's credentials or project being
	// wrong.
	PushOutcomeRejected      PushOutcome = "PUSH_OUTCOME_REJECTED"
	PushOutcomeFailed        PushOutcome = "PUSH_OUTCOME_FAILED"
	PushOutcomeProviderError PushOutcome = "PUSH_OUTCOME_PROVIDER_ERROR"

	// PushOutcomeUnspecified is protobuf's zero value, never an outcome.
	PushOutcomeUnspecified PushOutcome = "PUSH_OUTCOME_UNSPECIFIED"
)

// PushDevice is one device token to push to.
type PushDevice struct {
	Token string

	// Platform is what the token is for. It is reported back, not sent to
	// FCM, so it may be left unspecified.
	Platform PushPlatform
}

// PushAttachment is something for the app to fetch — a picture, a sound — by
// URL. FCM carries no bytes; the gateway puts the list in the push's data
// under the key "attachments".
type PushAttachment struct {
	Name string

	// URL must be https.
	URL string

	MIMEType  string
	SizeBytes int64
}

// Push is one push notification to send.
//
// Its target is exactly one of Devices, Topic and Condition.
type Push struct {
	// ProviderID is the push provider to send through.
	ProviderID string

	// IdempotencyKey is required, at most 200 bytes. The gateway answers a
	// repeat with the same key and the same push with the first send's
	// result, and with an IdempotencyKeyConflictError when the push differs.
	IdempotencyKey string

	// RecipientID is yours — a user id — and comes back in every webhook.
	RecipientID string

	Devices   []PushDevice
	Topic     string
	Condition string

	Title string
	Body  string

	// ImageURL is a picture FCM fetches and shows with the notification.
	ImageURL string

	// Sound is the sound to play: "default", or one the app bundles.
	Sound string

	AndroidChannelID string

	// Data is string data for the app. It may not use the key "attachments"
	// when Attachments is set.
	Data        map[string]string
	Attachments []PushAttachment

	CollapseKey string

	// TTL is how long FCM keeps trying to reach a device, in whole seconds.
	// Zero takes the provider's default.
	TTL time.Duration

	// AndroidPriority is "normal" or "high"; empty takes the provider's.
	AndroidPriority string

	// Metadata is yours, echoed back in every webhook for this push.
	Metadata map[string]string
}

// PushDelivery is one push to one target, as the gateway has it now.
type PushDelivery struct {
	ID         string
	MessageID  string
	ProviderID string

	// TargetDisplay is the target with a token shortened: the gateway never
	// sends a token back here. The full token is in a PushEvent.
	TargetDisplay string

	Platform    PushPlatform
	RecipientID string
	Outcome     PushOutcome
	Attempts    int

	// NextAttemptAt is when a queued or retrying delivery is due.
	NextAttemptAt time.Time

	// ErrorCode is FCM's or the gateway's: UNREGISTERED, UNAVAILABLE,
	// KNOWN_INVALID for a token the gateway skipped. ErrorMessage is prose.
	ErrorCode    string
	ErrorMessage string
	HTTPStatus   int

	FCMMessageID string

	// SkippedKnownInvalid is a token the gateway already knew was dead, so it
	// did not call FCM for it.
	SkippedKnownInvalid bool

	CreatedAt time.Time
	UpdatedAt time.Time

	// Responses is what the provider answered about this delivery: at most one
	// of each kind, the newest. Only PushMessage fills it.
	Responses []ProviderResponse
}

// PushResult is what SendPush queued.
type PushResult struct {
	// MessageID identifies the push in PushMessage and in every webhook.
	MessageID string

	// Deliveries has one entry per target.
	Deliveries []PushDelivery

	// Duplicate is a repeat of an earlier push with the same key: nothing
	// new was queued, and this is the first send's result.
	Duplicate bool
}

// PushMessage is a push as the gateway has it now.
type PushMessage struct {
	ID             string
	ProviderID     string
	IdempotencyKey string
	RecipientID    string
	Metadata       map[string]string
	CreatedAt      time.Time
	Deliveries     []PushDelivery
}

// SendPush queues a push and returns once the gateway has it stored, with one
// delivery per target. Each delivery starts PushOutcomeQueued — or
// PushOutcomeInvalidToken, for a token the gateway already knows is dead — and
// what became of it arrives later through the PUSH_* webhooks.
//
// The key needs the push:send scope. An error is a refusal — see
// IdempotencyKeyConflictError and AuthError; anything else keeps its code as
// an *APIError — or the transport error underneath. A push whose outcome is
// unknown is asked again only when the client was built with
// WithTransportRetries; every push carries a key, so the repeat finds the
// first one rather than sending a second.
func (c *Client) SendPush(ctx context.Context, push Push) (PushResult, error) {
	req, err := push.request()
	if err != nil {
		return PushResult{}, invalidMessage(err)
	}
	body, err := json.Marshal(req)
	if err != nil {
		return PushResult{}, invalidMessage(fmt.Errorf("panmail: encoding the push failed: %w", err))
	}

	retries := 0
	for {
		var decoded struct {
			MessageID  string             `json:"messageId"`
			Deliveries []pushDeliveryWire `json:"deliveries"`
			Duplicate  bool               `json:"duplicate"`
		}
		err := c.post(ctx, sendPushCall, body, &decoded)
		if err == nil {
			return PushResult{
				MessageID:  decoded.MessageID,
				Deliveries: deliveriesFromWire(decoded.Deliveries),
				Duplicate:  decoded.Duplicate,
			}, nil
		}
		if retries >= c.opts.transportRetries || ctx.Err() != nil || !unknownOutcome(err) {
			return PushResult{}, err
		}
		if sleepErr := sleep(ctx, transportBackoff(retries)); sleepErr != nil {
			return PushResult{}, errors.Join(err, sleepErr)
		}
		retries++
	}
}

// ValidatePush asks FCM to check a push without delivering it (FCM's
// validate_only), and answers with each target's outcome: an accepted one
// would have gone, a failed one carries FCM's ErrorCode. Nothing is stored
// and the key is ignored, except that tokens FCM reports as dead are
// recorded as dead, as a real send would. The key needs the push:send scope.
//
// The push is checked here as SendPush checks it, so it needs an
// idempotency key even though the gateway ignores it. Validating changes no
// delivery, so a transport failure is asked again when the client was built
// with WithTransportRetries.
func (c *Client) ValidatePush(ctx context.Context, push Push) ([]PushDelivery, error) {
	req, err := push.request()
	if err != nil {
		return nil, invalidMessage(err)
	}
	body, err := json.Marshal(map[string]any{"push": req})
	if err != nil {
		return nil, invalidMessage(fmt.Errorf("panmail: encoding the push failed: %w", err))
	}
	retries := 0
	for {
		var decoded struct {
			Deliveries []pushDeliveryWire `json:"deliveries"`
		}
		err := c.post(ctx, validatePushCall, body, &decoded)
		if err == nil {
			return deliveriesFromWire(decoded.Deliveries), nil
		}
		if retries >= c.opts.transportRetries || ctx.Err() != nil || !unknownOutcome(err) {
			return nil, err
		}
		if sleepErr := sleep(ctx, transportBackoff(retries)); sleepErr != nil {
			return nil, errors.Join(err, sleepErr)
		}
		retries++
	}
}

// PushMessage reads a push back: its deliveries as they stand now. The key
// needs the push:read scope. An unknown id is an *APIError with the code
// not_found. Nothing is retried; reading changes nothing.
func (c *Client) PushMessage(ctx context.Context, messageID string) (PushMessage, error) {
	if messageID == "" {
		return PushMessage{}, ErrNoPushMessageID
	}
	body, err := json.Marshal(map[string]string{"id": messageID})
	if err != nil {
		return PushMessage{}, fmt.Errorf("panmail: encoding the request failed: %w", err)
	}

	var decoded struct {
		Message *struct {
			ID             string             `json:"id"`
			ProviderID     string             `json:"providerId"`
			IdempotencyKey string             `json:"idempotencyKey"`
			RecipientID    string             `json:"recipientId"`
			Metadata       map[string]string  `json:"metadata"`
			CreatedAt      time.Time          `json:"createdAt"`
			Deliveries     []pushDeliveryWire `json:"deliveries"`
		} `json:"message"`
	}
	if err := c.post(ctx, getPushMessageCall, body, &decoded); err != nil {
		return PushMessage{}, err
	}
	if decoded.Message == nil {
		return PushMessage{}, errors.New("panmail: the gateway answered without the push")
	}
	m := decoded.Message
	return PushMessage{
		ID:             m.ID,
		ProviderID:     m.ProviderID,
		IdempotencyKey: m.IdempotencyKey,
		RecipientID:    m.RecipientID,
		Metadata:       m.Metadata,
		CreatedAt:      m.CreatedAt,
		Deliveries:     deliveriesFromWire(m.Deliveries),
	}, nil
}

// classifyPush is the push send's own reading of a refusal. already_exists is
// a reused key, as on the mail send, but failed_precondition is the gateway
// unable to decrypt the provider's credentials — not a suppressed recipient —
// and nothing on this path is rate limited, so neither is read into a type.
func classifyPush(apiErr *APIError, header http.Header) error {
	if effectiveCode(apiErr) == codeAlreadyExists {
		return &IdempotencyKeyConflictError{err: apiErr}
	}
	return classify(apiErr, header)
}

// sendPushRequest is SendPushRequest in protobuf JSON.
type sendPushRequest struct {
	ProviderID       string               `json:"providerId"`
	IdempotencyKey   string               `json:"idempotencyKey"`
	RecipientID      string               `json:"recipientId,omitempty"`
	Devices          []pushDeviceWire     `json:"devices,omitempty"`
	Topic            string               `json:"topic,omitempty"`
	Condition        string               `json:"condition,omitempty"`
	Title            string               `json:"title,omitempty"`
	Body             string               `json:"body,omitempty"`
	ImageURL         string               `json:"imageUrl,omitempty"`
	Sound            string               `json:"sound,omitempty"`
	AndroidChannelID string               `json:"androidChannelId,omitempty"`
	Data             map[string]string    `json:"data,omitempty"`
	Attachments      []pushAttachmentWire `json:"attachments,omitempty"`
	CollapseKey      string               `json:"collapseKey,omitempty"`
	TTLSeconds       int64                `json:"ttlSeconds,omitempty"`
	AndroidPriority  string               `json:"androidPriority,omitempty"`
	Metadata         map[string]string    `json:"metadata,omitempty"`
}

type pushDeviceWire struct {
	Token    string       `json:"token"`
	Platform PushPlatform `json:"platform,omitempty"`
}

// pushAttachmentWire carries SizeBytes as a string: it is an int64, which
// protobuf JSON writes as one so that no reader loses precision.
type pushAttachmentWire struct {
	Name      string `json:"name,omitempty"`
	URL       string `json:"url"`
	MIMEType  string `json:"mimeType,omitempty"`
	SizeBytes string `json:"sizeBytes,omitempty"`
}

func (p Push) request() (*sendPushRequest, error) {
	if p.IdempotencyKey == "" {
		return nil, ErrNoPushIdempotencyKey
	}
	if len(p.IdempotencyKey) > maxPushIdempotencyKeyLength {
		return nil, fmt.Errorf("panmail: a push idempotency key is %d bytes; the gateway takes at most %d",
			len(p.IdempotencyKey), maxPushIdempotencyKeyLength)
	}
	if p.ProviderID == "" {
		return nil, errors.New("panmail: a push needs a provider id")
	}
	targets := 0
	for _, set := range []bool{len(p.Devices) > 0, p.Topic != "", p.Condition != ""} {
		if set {
			targets++
		}
	}
	if targets != 1 {
		return nil, errors.New("panmail: a push needs exactly one of devices, a topic or a condition")
	}
	if p.TTL < 0 || p.TTL%time.Second != 0 {
		return nil, fmt.Errorf("panmail: a push ttl is whole seconds, not %v", p.TTL)
	}

	req := &sendPushRequest{
		ProviderID:       p.ProviderID,
		IdempotencyKey:   p.IdempotencyKey,
		RecipientID:      p.RecipientID,
		Topic:            p.Topic,
		Condition:        p.Condition,
		Title:            p.Title,
		Body:             p.Body,
		ImageURL:         p.ImageURL,
		Sound:            p.Sound,
		AndroidChannelID: p.AndroidChannelID,
		Data:             p.Data,
		CollapseKey:      p.CollapseKey,
		TTLSeconds:       int64(p.TTL / time.Second),
		AndroidPriority:  p.AndroidPriority,
		Metadata:         p.Metadata,
	}
	for _, d := range p.Devices {
		if d.Token == "" {
			return nil, errors.New("panmail: every push device needs a token")
		}
		req.Devices = append(req.Devices, pushDeviceWire(d))
	}
	for _, a := range p.Attachments {
		if !strings.HasPrefix(a.URL, "https://") {
			return nil, errors.New("panmail: every push attachment needs an https url")
		}
		wire := pushAttachmentWire{Name: a.Name, URL: a.URL, MIMEType: a.MIMEType}
		if a.SizeBytes != 0 {
			wire.SizeBytes = strconv.FormatInt(a.SizeBytes, 10)
		}
		req.Attachments = append(req.Attachments, wire)
	}
	return req, nil
}

// pushDeliveryWire is the part of PushDelivery this package reads. Its
// targetKind is not decoded: TargetDisplay says which target it is.
type pushDeliveryWire struct {
	ID                  string                 `json:"id"`
	MessageID           string                 `json:"messageId"`
	ProviderID          string                 `json:"providerId"`
	TargetDisplay       string                 `json:"targetDisplay"`
	Platform            enumName               `json:"platform"`
	RecipientID         string                 `json:"recipientId"`
	Outcome             enumName               `json:"outcome"`
	Attempts            int                    `json:"attempts"`
	NextAttemptAt       time.Time              `json:"nextAttemptAt"`
	ErrorCode           string                 `json:"errorCode"`
	ErrorMessage        string                 `json:"errorMessage"`
	HTTPStatus          int                    `json:"httpStatus"`
	FCMMessageID        string                 `json:"fcmMessageId"`
	SkippedKnownInvalid bool                   `json:"skippedKnownInvalid"`
	CreatedAt           time.Time              `json:"createdAt"`
	UpdatedAt           time.Time              `json:"updatedAt"`
	Responses           []providerResponseWire `json:"responses"`
}

func deliveriesFromWire(wire []pushDeliveryWire) []PushDelivery {
	out := make([]PushDelivery, 0, len(wire))
	for _, d := range wire {
		platform := PushPlatform(d.Platform)
		if platform == "" {
			platform = PushPlatformUnspecified
		}
		outcome := PushOutcome(d.Outcome)
		if outcome == "" {
			outcome = PushOutcomeUnspecified
		}
		out = append(out, PushDelivery{
			ID:                  d.ID,
			MessageID:           d.MessageID,
			ProviderID:          d.ProviderID,
			TargetDisplay:       d.TargetDisplay,
			Platform:            platform,
			RecipientID:         d.RecipientID,
			Outcome:             outcome,
			Attempts:            d.Attempts,
			NextAttemptAt:       d.NextAttemptAt,
			ErrorCode:           d.ErrorCode,
			ErrorMessage:        d.ErrorMessage,
			HTTPStatus:          d.HTTPStatus,
			FCMMessageID:        d.FCMMessageID,
			SkippedKnownInvalid: d.SkippedKnownInvalid,
			CreatedAt:           d.CreatedAt,
			UpdatedAt:           d.UpdatedAt,
			Responses:           responsesFromWire(d.Responses),
		})
	}
	return out
}
