package panmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// getEventProcedure is the Connect route for EventService.GetEvent, which
// carries what the mail provider answered about one recipient's copy.
const getEventProcedure = "/panmail.v1.EventService/GetEvent"

var getEventCall = call{procedure: getEventProcedure, what: "reading the event", classify: classify}

// ErrNoEventID reports a call for an event's responses that named no event.
var ErrNoEventID = errors.New("panmail: an event id is required")

// ProviderResponseKind says what a ProviderResponse answered.
type ProviderResponseKind string

// The gateway's enum names.
const (
	// ProviderResponseSend is the provider's answer to the send.
	ProviderResponseSend ProviderResponseKind = "PROVIDER_RESPONSE_KIND_SEND"

	// ProviderResponseDelivery is what the provider later said became of the
	// message. WhatsApp and email only.
	ProviderResponseDelivery ProviderResponseKind = "PROVIDER_RESPONSE_KIND_DELIVERY"

	// ProviderResponseUnspecified is the zero value protobuf requires.
	ProviderResponseUnspecified ProviderResponseKind = "PROVIDER_RESPONSE_KIND_UNSPECIFIED"
)

// ProviderResponse is the last thing a provider answered about a send, as it
// came, to show or log when a send did not go as expected.
//
// Its shape is the provider's own and can change without notice: read a
// send's outcome from the fields made for it, not from Body. The gateway keeps
// these for a limited time, and has none for a send older than the feature.
type ProviderResponse struct {
	Kind ProviderResponseKind

	// Source is who answered: Qontak, Meta, Twilio, Telegram, FCM, SMTP,
	// SendGrid, Postmark, Mailgun or SES.
	Source string

	// Via is how a delivery result came: "webhook" or "broadcast log". Empty
	// for the answer to a send.
	Via string

	// HTTPStatus is the HTTP status, or the SMTP reply code. Zero for a
	// webhook.
	HTTPStatus int

	// Body is JSON as the provider sent it, or plain text from one that
	// answers in text, such as an SMTP server. The gateway writes "[hidden]"
	// over tokens and secrets and cuts a body over 16 KiB, so it may not
	// parse. It can be empty: SendGrid accepts a message without a word.
	Body string

	At time.Time
}

type getEventRequest struct {
	ID          string `json:"id"`
	OmitMessage bool   `json:"omitMessage"`
}

type providerResponseWire struct {
	Kind       enumName  `json:"kind"`
	Source     string    `json:"source"`
	Via        string    `json:"via"`
	HTTPStatus int       `json:"httpStatus"`
	Body       string    `json:"body"`
	At         time.Time `json:"at"`
}

// responsesFromWire is nil when there are none: most answers that carry
// deliveries never have any.
func responsesFromWire(wire []providerResponseWire) []ProviderResponse {
	if len(wire) == 0 {
		return nil
	}
	out := make([]ProviderResponse, 0, len(wire))
	for _, r := range wire {
		out = append(out, ProviderResponse{
			Kind:       orName(r.Kind, ProviderResponseUnspecified),
			Source:     r.Source,
			Via:        r.Via,
			HTTPStatus: r.HTTPStatus,
			Body:       r.Body,
			At:         r.At,
		})
	}
	return out
}

// EventResponses returns what the mail provider answered about the copy of a
// message that one event is about, given that event's ID from MessageEvents:
// at most one answer of each kind, the newest. Every event of the same message
// and recipient has the same answers, so one call per recipient is enough.
//
// It is empty when the gateway has none: the message has not been tried yet,
// its event is too old, or the gateway predates provider responses. WhatsApp,
// Telegram and push sends carry theirs on each delivery instead.
//
// The key needs the events:read scope, as MessageEvents does. Nothing is
// retried; reading changes nothing.
func (c *Client) EventResponses(ctx context.Context, eventID string) ([]ProviderResponse, error) {
	if eventID == "" {
		return nil, ErrNoEventID
	}
	// The gateway's answer carries the whole email, attachments and all,
	// unless told to leave it out; a gateway that predates omitMessage ignores
	// it, and has no responses to return either.
	body, err := json.Marshal(getEventRequest{ID: eventID, OmitMessage: true})
	if err != nil {
		return nil, fmt.Errorf("panmail: encoding the request failed: %w", err)
	}
	var decoded struct {
		Responses []providerResponseWire `json:"responses"`
	}
	if err := c.post(ctx, getEventCall, body, &decoded); err != nil {
		return nil, err
	}
	return responsesFromWire(decoded.Responses), nil
}
