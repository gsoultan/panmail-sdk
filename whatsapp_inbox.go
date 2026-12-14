package panmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The procedures for answering a customer and finding a template. A reply
// needs the whatsapp:send scope, like a send; the template list needs
// whatsapp:read.
const (
	replyWhatsAppProcedure         = "/panmail.v1.WhatsAppService/ReplyWhatsApp"
	listWhatsAppTemplatesProcedure = "/panmail.v1.WhatsAppService/ListWhatsAppTemplates"
)

var (
	replyWhatsAppCall         = call{procedure: replyWhatsAppProcedure, what: "the WhatsApp reply", classify: classifyReply}
	listWhatsAppTemplatesCall = call{procedure: listWhatsAppTemplatesProcedure, what: "listing WhatsApp templates", classify: classify}
)

// ErrNoConversationID reports a reply that named no conversation.
var ErrNoConversationID = errors.New("panmail: a WhatsApp reply needs a conversation id")

// ErrNoWhatsAppProviderID reports a template list that named no provider.
var ErrNoWhatsAppProviderID = errors.New("panmail: a WhatsApp provider id is required")

// maxWhatsAppReplyText is WhatsApp's bound on a text message, in characters.
const maxWhatsAppReplyText = 4096

// The types a reply can be.
const (
	WhatsAppReplyText     = "text"
	WhatsAppReplyImage    = "image"
	WhatsAppReplyDocument = "document"
	WhatsAppReplyAudio    = "audio"
	WhatsAppReplyVideo    = "video"
)

// WhatsAppReply is a free message into a conversation a customer started.
// WhatsApp allows it only for 24 hours after the customer's last message:
// WhatsAppInbound.ReplyBefore says until when. After that, send a template.
type WhatsAppReply struct {
	// ConversationID is WhatsAppInbound.ConversationID.
	ConversationID string

	// Type is WhatsAppReplyText (the default) or a media type.
	Type string

	// Text is the message, or a media message's caption.
	Text string

	// MediaURL is, for media, a public https URL the provider can fetch.
	MediaURL string
}

// WhatsAppDirection is who wrote a chat message. A gateway newer than this
// SDK may send a value it does not know, carried as it came.
type WhatsAppDirection string

const (
	WhatsAppDirectionInbound     WhatsAppDirection = "WHATS_APP_DIRECTION_INBOUND"
	WhatsAppDirectionOutbound    WhatsAppDirection = "WHATS_APP_DIRECTION_OUTBOUND"
	WhatsAppDirectionUnspecified WhatsAppDirection = "WHATS_APP_DIRECTION_UNSPECIFIED"
)

// WhatsAppChatMessage is one message of a conversation.
type WhatsAppChatMessage struct {
	ID             string
	ConversationID string
	Direction      WhatsAppDirection
	SenderName     string
	Type           string
	Text           string
	MediaURL       string

	// Status is what WhatsApp reported for a reply; the WHATSAPP_STATUS
	// webhook does not carry replies, so read it here or in the console.
	Status       WhatsAppStatus
	ErrorMessage string
	CreatedAt    time.Time
}

// WhatsAppTemplate is a template as the gateway last copied it from the
// provider's API. Only an approved one can be sent.
type WhatsAppTemplate struct {
	ID         string
	ProviderID string
	Name       string
	Language   string
	Category   string

	// Status is the provider's word in upper case: APPROVED, PENDING,
	// REJECTED…
	Status string
	Body   string

	// HeaderJSON and ButtonsJSON are the provider's own JSON, empty when the
	// template has none. A media header's "format" says what HeaderParams a
	// send needs.
	HeaderJSON  string
	Footer      string
	ButtonsJSON string

	// Variables is how many {{n}} values the body takes: each recipient's
	// Values must hold that many.
	Variables int
	UpdatedAt time.Time
}

// Approved reports whether the template can be sent.
func (t WhatsAppTemplate) Approved() bool { return t.Status == "APPROVED" }

type whatsAppChatMessageWire struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversationId"`
	Direction      enumName  `json:"direction"`
	SenderName     string    `json:"senderName"`
	Type           string    `json:"type"`
	Text           string    `json:"text"`
	MediaURL       string    `json:"mediaUrl"`
	Status         enumName  `json:"status"`
	ErrorMessage   string    `json:"errorMessage"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (r WhatsAppReply) request() (map[string]string, error) {
	if r.ConversationID == "" {
		return nil, ErrNoConversationID
	}
	r.MediaURL = strings.TrimSpace(r.MediaURL)
	typ := strings.ToLower(strings.TrimSpace(r.Type))
	if typ == "" {
		typ = WhatsAppReplyText
	}
	switch typ {
	case WhatsAppReplyText:
		if strings.TrimSpace(r.Text) == "" {
			return nil, errors.New("panmail: a text reply needs text")
		}
		if r.MediaURL != "" {
			return nil, errors.New("panmail: a text reply takes no media URL")
		}
	case WhatsAppReplyImage, WhatsAppReplyDocument, WhatsAppReplyAudio, WhatsAppReplyVideo:
		if !strings.HasPrefix(r.MediaURL, "https://") {
			return nil, fmt.Errorf("panmail: a %s reply needs a public https media URL", typ)
		}
	default:
		return nil, fmt.Errorf("panmail: %q is not a WhatsApp reply type", r.Type)
	}
	if n := utf8.RuneCountInString(r.Text); n > maxWhatsAppReplyText {
		return nil, fmt.Errorf("panmail: a WhatsApp reply is %d characters; WhatsApp takes at most %d", n, maxWhatsAppReplyText)
	}
	req := map[string]string{"conversationId": r.ConversationID, "type": typ}
	if r.Text != "" {
		req["text"] = r.Text
	}
	if r.MediaURL != "" {
		req["mediaUrl"] = r.MediaURL
	}
	return req, nil
}

// ReplyWhatsApp sends a free message into a conversation, through whichever
// provider the conversation came in on. The key needs the whatsapp:send
// scope.
//
// After the 24-hour window the gateway refuses a reply, and the error
// satisfies errors.Is(err, ErrWhatsAppWindowClosed): send an approved
// template with SendWhatsApp instead. WhatsAppHistory reports each
// conversation's WindowOpen and WindowClosesAt beforehand. An unknown
// conversation is an *APIError with the code not_found. A reply carries no idempotency key, so it is never asked
// again, even with WithTransportRetries: a repeat could reach the customer
// twice.
func (c *Client) ReplyWhatsApp(ctx context.Context, reply WhatsAppReply) (WhatsAppChatMessage, error) {
	req, err := reply.request()
	if err != nil {
		return WhatsAppChatMessage{}, invalidMessage(err)
	}
	body, err := json.Marshal(req)
	if err != nil {
		return WhatsAppChatMessage{}, invalidMessage(fmt.Errorf("panmail: encoding the WhatsApp reply failed: %w", err))
	}
	var decoded struct {
		Message *whatsAppChatMessageWire `json:"message"`
	}
	if err := c.post(ctx, replyWhatsAppCall, body, &decoded); err != nil {
		return WhatsAppChatMessage{}, err
	}
	if decoded.Message == nil {
		return WhatsAppChatMessage{}, errors.New("panmail: the gateway answered without the WhatsApp reply")
	}
	return decoded.Message.message(), nil
}

func (m *whatsAppChatMessageWire) message() WhatsAppChatMessage {
	direction := WhatsAppDirection(m.Direction)
	if direction == "" {
		direction = WhatsAppDirectionUnspecified
	}
	status := WhatsAppStatus(m.Status)
	if status == "" {
		status = WhatsAppStatusUnspecified
	}
	return WhatsAppChatMessage{
		ID:             m.ID,
		ConversationID: m.ConversationID,
		Direction:      direction,
		SenderName:     m.SenderName,
		Type:           m.Type,
		Text:           m.Text,
		MediaURL:       m.MediaURL,
		Status:         status,
		ErrorMessage:   m.ErrorMessage,
		CreatedAt:      m.CreatedAt,
	}
}

// WhatsAppTemplates lists a provider's templates as the gateway last copied
// them from the provider's API, approved or not; a template made since is
// there once someone syncs in the console. The key needs the whatsapp:read
// scope. An unknown provider is an *APIError with the code not_found.
func (c *Client) WhatsAppTemplates(ctx context.Context, providerID string) ([]WhatsAppTemplate, error) {
	if providerID == "" {
		return nil, ErrNoWhatsAppProviderID
	}
	body, err := json.Marshal(map[string]string{"providerId": providerID})
	if err != nil {
		return nil, fmt.Errorf("panmail: encoding the request failed: %w", err)
	}
	var decoded struct {
		Templates []struct {
			ID          string    `json:"id"`
			ProviderID  string    `json:"providerId"`
			Name        string    `json:"name"`
			Language    string    `json:"language"`
			Category    string    `json:"category"`
			Status      string    `json:"status"`
			Body        string    `json:"body"`
			HeaderJSON  string    `json:"headerJson"`
			Footer      string    `json:"footer"`
			ButtonsJSON string    `json:"buttonsJson"`
			Variables   int       `json:"variables"`
			UpdatedAt   time.Time `json:"updatedAt"`
		} `json:"templates"`
	}
	if err := c.post(ctx, listWhatsAppTemplatesCall, body, &decoded); err != nil {
		return nil, err
	}
	out := make([]WhatsAppTemplate, len(decoded.Templates))
	for i, t := range decoded.Templates {
		out[i] = WhatsAppTemplate(t)
	}
	return out, nil
}
