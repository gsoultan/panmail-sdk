package panmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// The Connect routes for sending and reading a send. Replies and the
// template list are in whatsapp_inbox.go. The rest of the service —
// providers, numbers, template submission, the report, the inbox's lists —
// is the console's, and a sending key is not meant to reach it.
const (
	sendWhatsAppProcedure       = "/panmail.v1.WhatsAppService/SendWhatsApp"
	getWhatsAppMessageProcedure = "/panmail.v1.WhatsAppService/GetWhatsAppMessage"
)

// maxWhatsAppIdempotencyKeyLength is the gateway's bound on a WhatsApp key,
// in bytes.
const maxWhatsAppIdempotencyKeyLength = 200

var (
	sendWhatsAppCall       = call{procedure: sendWhatsAppProcedure, what: "the WhatsApp send", classify: classifyWhatsApp}
	getWhatsAppMessageCall = call{procedure: getWhatsAppMessageProcedure, what: "reading the WhatsApp send", classify: classify}
)

// ErrNoWhatsAppIdempotencyKey reports a WhatsApp send without an idempotency
// key. The gateway makes one up when none is given, which would make a repeat
// after an unknown outcome a second send; this client refuses instead.
var ErrNoWhatsAppIdempotencyKey = errors.New("panmail: a WhatsApp send needs an idempotency key")

// ErrNoWhatsAppMessageID reports a read of a WhatsApp send that named no
// message.
var ErrNoWhatsAppMessageID = errors.New("panmail: a WhatsApp message id is required")

// WhatsAppMode is how a send goes out.
type WhatsAppMode string

const (
	// WhatsAppModeDirect is the gateway sending to each number itself,
	// within the number's rate limit, with one delivery per number.
	WhatsAppModeDirect WhatsAppMode = "WHATS_APP_SEND_MODE_DIRECT"

	// WhatsAppModeBulk is one Qontak broadcast made from the whole list
	// (Qontak providers only; Meta and Twilio refuse it),
	// for thousands of numbers. Qontak takes one every five minutes per
	// organization.
	WhatsAppModeBulk WhatsAppMode = "WHATS_APP_SEND_MODE_BULK"

	// WhatsAppModeUnspecified is protobuf's zero value. Sent, the gateway
	// refuses it.
	WhatsAppModeUnspecified WhatsAppMode = "WHATS_APP_SEND_MODE_UNSPECIFIED"
)

// WhatsAppOutcome is whether the provider (Qontak, Meta or Twilio) took a
// send to one number.
type WhatsAppOutcome string

const (
	// WhatsAppOutcomeQueued is every new direct delivery: SendWhatsApp
	// returns before the provider is called.
	WhatsAppOutcomeQueued WhatsAppOutcome = "WHATS_APP_OUTCOME_QUEUED"

	// WhatsAppOutcomeAccepted is the provider taking it. What WhatsApp did next is
	// the delivery's Status.
	WhatsAppOutcomeAccepted WhatsAppOutcome = "WHATS_APP_OUTCOME_ACCEPTED"

	// WhatsAppOutcomeRetrying is the provider busy or unreachable before the
	// request left; it goes again at NextAttemptAt.
	WhatsAppOutcomeRetrying WhatsAppOutcome = "WHATS_APP_OUTCOME_RETRYING"

	// WhatsAppOutcomeFailed is final: the provider refused it, the retries ran
	// out, or the outcome is unknown and the gateway will not risk sending it
	// twice. ErrorMessage says which.
	WhatsAppOutcomeFailed WhatsAppOutcome = "WHATS_APP_OUTCOME_FAILED"

	// WhatsAppOutcomeUnspecified is protobuf's zero value, never an outcome.
	WhatsAppOutcomeUnspecified WhatsAppOutcome = "WHATS_APP_OUTCOME_UNSPECIFIED"
)

// WhatsAppStatus is what WhatsApp reported for an accepted message.
type WhatsAppStatus string

const (
	WhatsAppStatusPending   WhatsAppStatus = "WHATS_APP_STATUS_PENDING"
	WhatsAppStatusSent      WhatsAppStatus = "WHATS_APP_STATUS_SENT"
	WhatsAppStatusDelivered WhatsAppStatus = "WHATS_APP_STATUS_DELIVERED"
	WhatsAppStatusRead      WhatsAppStatus = "WHATS_APP_STATUS_READ"
	WhatsAppStatusFailed    WhatsAppStatus = "WHATS_APP_STATUS_FAILED"

	// WhatsAppStatusUnspecified is nothing reported yet.
	WhatsAppStatusUnspecified WhatsAppStatus = "WHATS_APP_STATUS_UNSPECIFIED"
)

// WhatsAppRecipient is one number to send a template to.
type WhatsAppRecipient struct {
	// Number is in international form, such as 6281234567890; "+", spaces,
	// dashes and brackets are allowed and dropped.
	Number string

	// Name is the customer's, one line.
	Name string

	// Values fill the template's {{1}}, {{2}}… in order: exactly as many as
	// the template has. WhatsApp refuses a value with a line break, a tab or
	// more than four spaces in a row.
	Values []string
}

// WhatsAppHeaderParam is one value for a template's header: for a media
// header, "url" and, for a document, "filename".
type WhatsAppHeaderParam struct {
	Key   string
	Value string
}

// WhatsAppButtonParam is one value for a template's button, such as the
// variable part of a URL button.
type WhatsAppButtonParam struct {
	Index string
	Type  string
	Value string
}

// WhatsApp is one template send to one number or many.
type WhatsApp struct {
	// ProviderID is the WhatsApp number to send from.
	ProviderID string

	// TemplateID is an approved template of that number's, as the gateway
	// stores it. Language is its language, such as "id"; empty takes the
	// template's.
	TemplateID string
	Language   string

	// IdempotencyKey is required, at most 200 bytes. The gateway answers a
	// repeat with the same key and the same send with the first send's
	// result, and with an IdempotencyKeyConflictError when the send differs.
	IdempotencyKey string

	Recipients []WhatsAppRecipient

	// Mode is WhatsAppModeDirect or WhatsAppModeBulk. Empty is direct.
	Mode WhatsAppMode

	// Name is for finding the send later.
	Name string

	// HeaderFormat is the template header's: IMAGE, VIDEO, DOCUMENT or TEXT,
	// needed only with HeaderParams.
	HeaderFormat string
	HeaderParams []WhatsAppHeaderParam
	Buttons      []WhatsAppButtonParam

	// SendAt schedules a bulk send, at most 30 days ahead. A direct send
	// goes now; the gateway refuses SendAt on one.
	SendAt time.Time

	// Metadata is yours, echoed back in every webhook for this send.
	Metadata map[string]string
}

// WhatsAppDelivery is one number of a send, as the gateway has it now.
type WhatsAppDelivery struct {
	ID         string
	MessageID  string
	ProviderID string

	ToNumber string
	ToName   string

	Outcome WhatsAppOutcome
	Status  WhatsAppStatus

	// StatusAt is when WhatsApp last reported a status.
	StatusAt time.Time

	Attempts int

	// NextAttemptAt is when a queued or retrying delivery is due.
	NextAttemptAt time.Time

	// BroadcastID is the provider's id for the send (a Qontak broadcast, a
	// Meta wamid or a Twilio message SID); WhatsAppMessageID is WhatsApp's own.
	BroadcastID       string
	WhatsAppMessageID string

	HTTPStatus   int
	ErrorMessage string

	CreatedAt time.Time
	UpdatedAt time.Time

	// Responses is what the provider answered about this delivery: at most one
	// of each kind, the newest. Only WhatsAppMessage fills it.
	Responses []ProviderResponse
}

// WhatsAppMessage is a send as the gateway has it now.
type WhatsAppMessage struct {
	ID             string
	ProviderID     string
	IdempotencyKey string
	Name           string
	Mode           WhatsAppMode
	TemplateID     string
	TemplateName   string
	Language       string

	// Recipients is how many numbers the send has.
	Recipients int

	// BroadcastID, BulkState and BulkError are a bulk send's: Qontak's
	// broadcast and how far it got — WHATS_APP_BULK_STATE_UPLOADING,
	// IMPORTING, SENT or FAILED.
	BroadcastID string
	BulkState   string
	BulkError   string

	SendAt    time.Time
	Metadata  map[string]string
	CreatedAt time.Time

	Deliveries []WhatsAppDelivery

	// Responses is what the provider answered to a bulk send as a whole. Only
	// WhatsAppMessage fills it.
	Responses []ProviderResponse
}

// WhatsAppResult is what SendWhatsApp queued.
type WhatsAppResult struct {
	Message WhatsAppMessage

	// Duplicate is a repeat of an earlier send with the same key: nothing
	// new was queued, and this is the first send's result.
	Duplicate bool
}

// SendWhatsApp queues a template send and returns once the gateway has it
// stored. A direct send's deliveries start WhatsAppOutcomeQueued; a bulk
// send is one Qontak broadcast, whose progress is the message's BulkState.
// What became of each number arrives later through the WHATSAPP_* webhooks.
//
// The key needs the whatsapp:send scope. An error is a refusal — see
// IdempotencyKeyConflictError and AuthError; anything else keeps its code as
// an *APIError (the send never calls the provider inline, so a failed_precondition
// is never a suppressed recipient) — or the transport error
// underneath. A send whose outcome is unknown is asked again only when the
// client was built with WithTransportRetries; every send carries a key, so
// the repeat finds the first one rather than sending a second.
func (c *Client) SendWhatsApp(ctx context.Context, send WhatsApp) (WhatsAppResult, error) {
	req, err := send.request()
	if err != nil {
		return WhatsAppResult{}, invalidMessage(err)
	}
	body, err := json.Marshal(req)
	if err != nil {
		return WhatsAppResult{}, invalidMessage(fmt.Errorf("panmail: encoding the WhatsApp send failed: %w", err))
	}

	retries := 0
	for {
		var decoded struct {
			Message   *whatsAppMessageWire `json:"message"`
			Duplicate bool                 `json:"duplicate"`
		}
		err := c.post(ctx, sendWhatsAppCall, body, &decoded)
		if err == nil {
			if decoded.Message == nil {
				return WhatsAppResult{}, errors.New("panmail: the gateway answered without the WhatsApp send")
			}
			return WhatsAppResult{Message: decoded.Message.message(), Duplicate: decoded.Duplicate}, nil
		}
		if retries >= c.opts.transportRetries || ctx.Err() != nil || !unknownOutcome(err) {
			return WhatsAppResult{}, err
		}
		if sleepErr := sleep(ctx, transportBackoff(retries)); sleepErr != nil {
			return WhatsAppResult{}, errors.Join(err, sleepErr)
		}
		retries++
	}
}

// WhatsAppMessage reads a send back: its deliveries as they stand now. The
// key needs the whatsapp:read scope. An unknown id is an *APIError with the
// code not_found. Nothing is retried; reading changes nothing.
func (c *Client) WhatsAppMessage(ctx context.Context, messageID string) (WhatsAppMessage, error) {
	if messageID == "" {
		return WhatsAppMessage{}, ErrNoWhatsAppMessageID
	}
	body, err := json.Marshal(map[string]string{"id": messageID})
	if err != nil {
		return WhatsAppMessage{}, fmt.Errorf("panmail: encoding the request failed: %w", err)
	}
	var decoded struct {
		Message *whatsAppMessageWire `json:"message"`
	}
	if err := c.post(ctx, getWhatsAppMessageCall, body, &decoded); err != nil {
		return WhatsAppMessage{}, err
	}
	if decoded.Message == nil {
		return WhatsAppMessage{}, errors.New("panmail: the gateway answered without the WhatsApp send")
	}
	return decoded.Message.message(), nil
}

// classifyWhatsApp is the WhatsApp send's reading of a refusal: already_exists
// is a reused key. Nothing on this procedure is a suppressed recipient, so a
// failed_precondition is left an *APIError rather than read as one.
func classifyWhatsApp(apiErr *APIError, header http.Header) error {
	if effectiveCode(apiErr) == codeAlreadyExists {
		return &IdempotencyKeyConflictError{err: apiErr}
	}
	return classify(apiErr, header)
}

// sendWhatsAppRequest is SendWhatsAppRequest in protobuf JSON.
type sendWhatsAppRequest struct {
	ProviderID     string                `json:"providerId"`
	TemplateID     string                `json:"templateId"`
	Language       string                `json:"language,omitempty"`
	Recipients     []whatsAppRecipient   `json:"recipients"`
	Mode           WhatsAppMode          `json:"mode"`
	Name           string                `json:"name,omitempty"`
	HeaderFormat   string                `json:"headerFormat,omitempty"`
	HeaderParams   []whatsAppHeaderParam `json:"headerParams,omitempty"`
	Buttons        []whatsAppButtonParam `json:"buttons,omitempty"`
	SendAt         string                `json:"sendAt,omitempty"`
	IdempotencyKey string                `json:"idempotencyKey"`
	Metadata       map[string]string     `json:"metadata,omitempty"`
}

type whatsAppRecipient struct {
	Number string   `json:"number"`
	Name   string   `json:"name,omitempty"`
	Values []string `json:"values,omitempty"`
}

type whatsAppHeaderParam struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type whatsAppButtonParam struct {
	Index string `json:"index,omitempty"`
	Type  string `json:"type,omitempty"`
	Value string `json:"value"`
}

func (w WhatsApp) request() (*sendWhatsAppRequest, error) {
	if w.IdempotencyKey == "" {
		return nil, ErrNoWhatsAppIdempotencyKey
	}
	if len(w.IdempotencyKey) > maxWhatsAppIdempotencyKeyLength {
		return nil, fmt.Errorf("panmail: a WhatsApp idempotency key is %d bytes; the gateway takes at most %d",
			len(w.IdempotencyKey), maxWhatsAppIdempotencyKeyLength)
	}
	if w.ProviderID == "" {
		return nil, errors.New("panmail: a WhatsApp send needs a provider id")
	}
	if w.TemplateID == "" {
		return nil, errors.New("panmail: a WhatsApp send needs a template id")
	}
	if len(w.Recipients) == 0 {
		return nil, errors.New("panmail: a WhatsApp send needs at least one recipient")
	}
	mode := w.Mode
	switch mode {
	case "":
		mode = WhatsAppModeDirect
	case WhatsAppModeDirect, WhatsAppModeBulk:
	default:
		return nil, fmt.Errorf("panmail: %q is not a WhatsApp send mode", w.Mode)
	}
	if !w.SendAt.IsZero() && mode != WhatsAppModeBulk {
		return nil, errors.New("panmail: only a bulk WhatsApp send can be scheduled")
	}

	req := &sendWhatsAppRequest{
		ProviderID:     w.ProviderID,
		TemplateID:     w.TemplateID,
		Language:       w.Language,
		Mode:           mode,
		Name:           w.Name,
		HeaderFormat:   w.HeaderFormat,
		IdempotencyKey: w.IdempotencyKey,
		Metadata:       w.Metadata,
	}
	if !w.SendAt.IsZero() {
		req.SendAt = w.SendAt.UTC().Format(time.RFC3339)
	}
	for _, r := range w.Recipients {
		if r.Number == "" {
			return nil, errors.New("panmail: every WhatsApp recipient needs a number")
		}
		req.Recipients = append(req.Recipients, whatsAppRecipient(r))
	}
	for _, p := range w.HeaderParams {
		req.HeaderParams = append(req.HeaderParams, whatsAppHeaderParam(p))
	}
	for _, b := range w.Buttons {
		req.Buttons = append(req.Buttons, whatsAppButtonParam(b))
	}
	return req, nil
}

// whatsAppMessageWire is WhatsAppMessage in protobuf JSON. Its int32 fields
// are numbers; protobuf JSON leaves a zero value out.
type whatsAppMessageWire struct {
	ID             string                 `json:"id"`
	ProviderID     string                 `json:"providerId"`
	IdempotencyKey string                 `json:"idempotencyKey"`
	Name           string                 `json:"name"`
	Mode           enumName               `json:"mode"`
	TemplateID     string                 `json:"templateId"`
	TemplateName   string                 `json:"templateName"`
	Language       string                 `json:"language"`
	Recipients     int                    `json:"recipients"`
	BroadcastID    string                 `json:"broadcastId"`
	BulkState      enumName               `json:"bulkState"`
	BulkError      string                 `json:"bulkError"`
	SendAt         time.Time              `json:"sendAt"`
	Metadata       map[string]string      `json:"metadata"`
	CreatedAt      time.Time              `json:"createdAt"`
	Deliveries     []whatsAppDeliveryWire `json:"deliveries"`
	Responses      []providerResponseWire `json:"responses"`
}

type whatsAppDeliveryWire struct {
	ID                string                 `json:"id"`
	MessageID         string                 `json:"messageId"`
	ProviderID        string                 `json:"providerId"`
	ToNumber          string                 `json:"toNumber"`
	ToName            string                 `json:"toName"`
	Outcome           enumName               `json:"outcome"`
	Status            enumName               `json:"status"`
	StatusAt          time.Time              `json:"statusAt"`
	Attempts          int                    `json:"attempts"`
	NextAttemptAt     time.Time              `json:"nextAttemptAt"`
	BroadcastID       string                 `json:"broadcastId"`
	WhatsAppMessageID string                 `json:"whatsappMessageId"`
	HTTPStatus        int                    `json:"httpStatus"`
	ErrorMessage      string                 `json:"errorMessage"`
	CreatedAt         time.Time              `json:"createdAt"`
	UpdatedAt         time.Time              `json:"updatedAt"`
	Responses         []providerResponseWire `json:"responses"`
}

func (m *whatsAppMessageWire) message() WhatsAppMessage {
	mode := WhatsAppMode(m.Mode)
	if mode == "" {
		mode = WhatsAppModeUnspecified
	}
	bulk := string(m.BulkState)
	if bulk == "" {
		bulk = "WHATS_APP_BULK_STATE_UNSPECIFIED"
	}
	out := WhatsAppMessage{
		ID:             m.ID,
		ProviderID:     m.ProviderID,
		IdempotencyKey: m.IdempotencyKey,
		Name:           m.Name,
		Mode:           mode,
		TemplateID:     m.TemplateID,
		TemplateName:   m.TemplateName,
		Language:       m.Language,
		Recipients:     m.Recipients,
		BroadcastID:    m.BroadcastID,
		BulkState:      bulk,
		BulkError:      m.BulkError,
		SendAt:         m.SendAt,
		Metadata:       m.Metadata,
		CreatedAt:      m.CreatedAt,
		Deliveries:     make([]WhatsAppDelivery, 0, len(m.Deliveries)),
		Responses:      responsesFromWire(m.Responses),
	}
	for _, d := range m.Deliveries {
		outcome := WhatsAppOutcome(d.Outcome)
		if outcome == "" {
			outcome = WhatsAppOutcomeUnspecified
		}
		status := WhatsAppStatus(d.Status)
		if status == "" {
			status = WhatsAppStatusUnspecified
		}
		out.Deliveries = append(out.Deliveries, WhatsAppDelivery{
			ID:                d.ID,
			MessageID:         d.MessageID,
			ProviderID:        d.ProviderID,
			ToNumber:          d.ToNumber,
			ToName:            d.ToName,
			Outcome:           outcome,
			Status:            status,
			StatusAt:          d.StatusAt,
			Attempts:          d.Attempts,
			NextAttemptAt:     d.NextAttemptAt,
			BroadcastID:       d.BroadcastID,
			WhatsAppMessageID: d.WhatsAppMessageID,
			HTTPStatus:        d.HTTPStatus,
			ErrorMessage:      d.ErrorMessage,
			CreatedAt:         d.CreatedAt,
			UpdatedAt:         d.UpdatedAt,
			Responses:         responsesFromWire(d.Responses),
		})
	}
	return out
}
