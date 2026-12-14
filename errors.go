package panmail

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// APIError is a refusal the client has no more specific type for. Code is the
// Connect error code the gateway sent — "invalid_argument", "internal" and so
// on — and Status is the HTTP status it arrived with.
//
// Code tells you whether retrying can help. "unknown" is a failure — storage,
// a provider connection — and is the one worth a backoff. Everything else is a
// refusal: the same request answered the same way until something changes, so
// "invalid_argument" wants the request fixed rather than repeated. The refusals
// worth branching on have their own types; this is what is left.
type APIError struct {
	Code    string
	Message string
	Status  int
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("panmail: the gateway refused the request: %s (http %d)", e.Code, e.Status)
	}
	return fmt.Sprintf("panmail: %s: %s", e.Code, e.Message)
}

// RateLimitedError reports a send over a configured rate. The message was not
// accepted, so sending it again after RetryAfter is safe.
//
// The rate is the tenant's, or the provider's the message named — the gateway
// gives each provider its own ceiling and decides both in one step, and the
// refusal does not say which one was hit. RetryAfter is right either way: it is
// how long until the combined decision would allow the send. What it cannot
// tell you is whether a different provider would have taken the message now,
// which is sometimes the thing worth knowing.
type RateLimitedError struct {
	RetryAfter time.Duration
	err        error
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("panmail: send rate exceeded, retry after %s: %v", e.RetryAfter, e.err)
}

func (e *RateLimitedError) Unwrap() error { return e.err }

// BacklogFullError reports that the tenant already has more queued than its
// own send rate can drain in the near future. The message was not accepted.
//
// Unlike a rate refusal this carries no delay, because there is none to give:
// a queue clearing is not something a caller can schedule against. Retrying on
// a timer will not help, and retrying immediately makes the wait longer for
// everything already queued. Slow down, or stop.
type BacklogFullError struct {
	err error
}

func (e *BacklogFullError) Error() string {
	return fmt.Sprintf("panmail: the tenant's queue is too deep to accept more: %v", e.err)
}

func (e *BacklogFullError) Unwrap() error { return e.err }

// SuppressedRecipientError reports a send addressed to someone on the tenant's
// suppression list.
//
// It refuses the whole message, not just that recipient's copy, and it will be
// refused identically until the address is removed from the send or the
// suppression is lifted. Retrying spends attempts on an answer that cannot
// move.
//
// The address and the reason are in the message rather than in fields. The
// gateway sends them as prose, and parsing prose would make this client break
// the next time somebody rewords it — a worse dependency than reading the
// message.
type SuppressedRecipientError struct {
	err error
}

func (e *SuppressedRecipientError) Error() string {
	return fmt.Sprintf("panmail: a recipient is suppressed, so the whole message was refused: %v", e.err)
}

func (e *SuppressedRecipientError) Unwrap() error { return e.err }

// IdempotencyKeyConflictError reports a send whose idempotency key the gateway
// had already accepted, within the last 24 hours, for a different request.
//
// Nothing was sent. Answering with the first message would tell the caller
// something it did not ask for had gone out, and queueing this one would make
// the key mean nothing, so the gateway does neither. It is a bug in how keys
// are chosen — two different messages given the same one — and repeating it
// gets the same answer until the key changes or the day is out.
type IdempotencyKeyConflictError struct {
	err error
}

func (e *IdempotencyKeyConflictError) Error() string {
	return fmt.Sprintf("panmail: the idempotency key was already used for a different message: %v", e.err)
}

func (e *IdempotencyKeyConflictError) Unwrap() error { return e.err }

// AuthError reports that the API key was missing, rejected, or lacks the scope
// the call needs: email:send to send, providers:read to list providers. The
// gateway names the missing scope in the message.
type AuthError struct {
	err error
}

func (e *AuthError) Error() string {
	return fmt.Sprintf("panmail: the api key was not accepted: %v", e.err)
}

func (e *AuthError) Unwrap() error { return e.err }

// Connect error codes this client acts on. The protocol sends the code in the
// body as well as mapping it to an HTTP status, and the body is what is
// authoritative — a proxy is free to rewrite a status, and some do.
const (
	codeResourceExhausted = "resource_exhausted"
	codeUnauthenticated   = "unauthenticated"
	codePermissionDenied  = "permission_denied"

	// codeFailedPrecondition is the gateway's answer to a suppressed
	// recipient, and only to that on the send path. It is documented as such
	// rather than inferred: before the gateway had a code for it, a suppressed
	// recipient arrived as "unknown" with a 500 and was indistinguishable from
	// the gateway having broken.
	codeFailedPrecondition = "failed_precondition"

	// codeAlreadyExists is a send's idempotency key reused for a different
	// request, and only that on the send path.
	codeAlreadyExists = "already_exists"

	// codeAborted is the gateway saying a concurrent send with the same
	// idempotency key holds it and its outcome cannot be read yet. It is
	// sent only for a keyed send, and asking again finds the first message;
	// see unknownOutcome.
	codeAborted = "aborted"
)

// classifySend turns a refusal of a send into something a caller can act on.
//
// The gateway answers both of its capacity refusals with resource_exhausted,
// deliberately: they are the same answer to the client — you are asking for
// more than you may have. What separates them is Retry-After, which the rate
// limiter sets and the backlog check does not, because only one of the two has
// a delay worth quoting. That is the discrimination here, and it is why
// removing Retry-After from the rate refusal would silently reclassify every
// rate limit as a full queue.
func classifySend(apiErr *APIError, header http.Header) error {
	switch effectiveCode(apiErr) {
	case codeResourceExhausted:
		if retryAfter, ok := retryAfter(header); ok {
			return &RateLimitedError{RetryAfter: retryAfter, err: apiErr}
		}
		return &BacklogFullError{err: apiErr}
	case codeFailedPrecondition:
		return &SuppressedRecipientError{err: apiErr}
	case codeAlreadyExists:
		return &IdempotencyKeyConflictError{err: apiErr}
	default:
		return classify(apiErr, header)
	}
}

// classify is the part of classifySend that holds for every call: a key the
// gateway would not take. Everything else keeps its code as an *APIError. The
// other refusals with types of their own are answers to a send — a full
// queue, a suppressed recipient — and would be lies read into the same code
// from a listing.
func classify(apiErr *APIError, _ http.Header) error {
	switch effectiveCode(apiErr) {
	case codeUnauthenticated, codePermissionDenied:
		return &AuthError{err: apiErr}
	default:
		return apiErr
	}
}

// effectiveCode is the Connect code, or the one the HTTP status implies when
// the body carried none — which is what a proxy returning its own error page
// looks like. APIError.Code itself is left as the gateway sent it.
func effectiveCode(apiErr *APIError) string {
	if apiErr.Code != "" {
		return apiErr.Code
	}
	switch apiErr.Status {
	case http.StatusTooManyRequests:
		return codeResourceExhausted
	case http.StatusUnauthorized:
		return codeUnauthenticated
	case http.StatusForbidden:
		return codePermissionDenied
	default:
		return ""
	}
}

func retryAfter(header http.Header) (time.Duration, bool) {
	value := header.Get("Retry-After")
	if value == "" {
		return 0, false
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 0 {
		// A header this client cannot read is not a reason to call the refusal
		// something else: it is still a rate limit, just one with no usable
		// delay attached.
		return 0, true
	}
	return time.Duration(seconds) * time.Second, true
}

// ErrWhatsAppWindowClosed reports a free WhatsApp reply after the customer's
// 24-hour window: only an approved template can reach them now. Check it with
// errors.Is; errors.As still finds the *APIError underneath, with the code
// failed_precondition.
var ErrWhatsAppWindowClosed = errors.New("panmail: the WhatsApp 24-hour window is closed; send an approved template instead")

// whatsAppWindowClosedError carries the gateway's refusal and answers
// errors.Is for ErrWhatsAppWindowClosed.
type whatsAppWindowClosedError struct {
	err *APIError
}

func (e *whatsAppWindowClosedError) Error() string {
	return ErrWhatsAppWindowClosed.Error() + ": " + e.err.Error()
}

func (e *whatsAppWindowClosedError) Unwrap() error { return e.err }

func (e *whatsAppWindowClosedError) Is(target error) bool { return target == ErrWhatsAppWindowClosed }

// windowClosedMessage reports whether a refusal's message names the 24-hour
// window, as "24 hours" or "24-hour".
func windowClosedMessage(message string) bool {
	return strings.Contains(message, "24 hour") || strings.Contains(message, "24-hour")
}

// classifyReply tells a closed window from the reply's other refusals. The
// gateway gives it the code failed_precondition and a message naming the 24
// hours; the code alone is not enough, since a disabled provider shares it.
func classifyReply(apiErr *APIError, header http.Header) error {
	if effectiveCode(apiErr) == codeFailedPrecondition && windowClosedMessage(apiErr.Message) {
		return &whatsAppWindowClosedError{err: apiErr}
	}
	return classify(apiErr, header)
}

// InvalidMessageError is a send this client refused before sending it: a
// field missing, out of range or contradicting another, or a message that
// cannot be encoded. Nothing reached the gateway, so nothing was sent, and the
// same send will be refused again until it is changed. PHP throws
// InvalidMessageException for the same cases.
//
// It is what separates "not sent" from "not known": a caller that keeps a
// duplicate guard while a send's outcome is unknown can release it on this
// error. The text is the underlying error's, and the sentinels a caller
// already matches, such as ErrNoTelegramIdempotencyKey, are still found by
// errors.Is.
type InvalidMessageError struct {
	err error
}

func (e *InvalidMessageError) Error() string { return e.err.Error() }

func (e *InvalidMessageError) Unwrap() error { return e.err }

// invalidMessage marks a send's local refusal; nil stays nil.
func invalidMessage(err error) error {
	if err == nil {
		return nil
	}
	return &InvalidMessageError{err: err}
}
