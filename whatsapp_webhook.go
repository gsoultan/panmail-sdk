package panmail

import (
	"encoding/json"
	"time"
)

// WhatsAppEvent is the payload of TriggerEventWhatsAppAccepted,
// WhatsAppFailed and WhatsAppStatus. A bulk send's accepted and failed
// events carry the whole send — Recipients and no ToNumber; every other one
// is one number.
type WhatsAppEvent struct {
	// MessageID is the send SendWhatsApp returned; DeliveryID is this
	// number's, empty on a bulk send's own event.
	MessageID  string
	DeliveryID string
	ProviderID string

	// Mode is the full name, the same constant a send carries, though the
	// webhook spells it short.
	Mode         WhatsAppMode
	TemplateName string

	ToNumber string
	ToName   string

	// Recipients is a bulk send's number of recipients.
	Recipients int

	// Outcome is whether the provider took it; Status what WhatsApp reported
	// next, WhatsAppStatusUnspecified until it has.
	Outcome WhatsAppOutcome
	Status  WhatsAppStatus

	BroadcastID       string
	WhatsAppMessageID string
	Attempts          int
	ErrorMessage      string

	// Metadata is the send's own, as it was sent.
	Metadata map[string]string
}

// WhatsAppInbound is the payload of TriggerEventWhatsAppMessageReceived: a
// customer writing to one of the tenant's numbers.
type WhatsAppInbound struct {
	ProviderID     string
	ConversationID string
	MessageID      string
	RoomID         string

	// From is the customer's number; Name what WhatsApp calls them.
	From string
	Name string

	// Type is "text", "image", "document", "audio", "video" or another
	// WhatsApp message type. MediaURL is set for media.
	Type     string
	Text     string
	MediaURL string

	// ReplyBefore is when WhatsApp's 24-hour window closes: free-text
	// replies are allowed until then, a template after.
	ReplyBefore time.Time
	ReceivedAt  time.Time
}

// WhatsAppTemplateStatus is the payload of
// TriggerEventWhatsAppTemplateStatus: WhatsApp's review of a template.
type WhatsAppTemplateStatus struct {
	ProviderID string
	TemplateID string
	Name       string
	Language   string
	Category   string

	// Status is WhatsApp's: APPROVED, REJECTED, PENDING….
	Status string
}

func (*WhatsAppEvent) isWebhookPayload()          {}
func (*WhatsAppInbound) isWebhookPayload()        {}
func (*WhatsAppTemplateStatus) isWebhookPayload() {}

func decodeWhatsAppEvent(data json.RawMessage) (*WhatsAppEvent, error) {
	var wire struct {
		MessageID         string            `json:"message_id"`
		DeliveryID        string            `json:"delivery_id"`
		ProviderID        string            `json:"provider_id"`
		Mode              string            `json:"mode"`
		TemplateName      string            `json:"template_name"`
		ToNumber          string            `json:"to_number"`
		ToName            string            `json:"to_name"`
		Recipients        int               `json:"recipients"`
		Outcome           string            `json:"outcome"`
		Status            string            `json:"status"`
		BroadcastID       string            `json:"broadcast_id"`
		WhatsAppMessageID string            `json:"whatsapp_message_id"`
		Attempts          int               `json:"attempts"`
		ErrorMessage      string            `json:"error_message"`
		Metadata          map[string]string `json:"metadata"`
	}
	if err := decodeStrict(data, &wire); err != nil {
		return nil, err
	}
	return &WhatsAppEvent{
		MessageID:         wire.MessageID,
		DeliveryID:        wire.DeliveryID,
		ProviderID:        wire.ProviderID,
		Mode:              WhatsAppMode(fullEnumName("WHATS_APP_SEND_MODE_", wire.Mode)),
		TemplateName:      wire.TemplateName,
		ToNumber:          wire.ToNumber,
		ToName:            wire.ToName,
		Recipients:        wire.Recipients,
		Outcome:           WhatsAppOutcome(fullEnumName("WHATS_APP_OUTCOME_", wire.Outcome)),
		Status:            WhatsAppStatus(fullEnumName("WHATS_APP_STATUS_", wire.Status)),
		BroadcastID:       wire.BroadcastID,
		WhatsAppMessageID: wire.WhatsAppMessageID,
		Attempts:          wire.Attempts,
		ErrorMessage:      wire.ErrorMessage,
		Metadata:          wire.Metadata,
	}, nil
}

func decodeWhatsAppInbound(data json.RawMessage) (*WhatsAppInbound, error) {
	var wire struct {
		ProviderID     string `json:"provider_id"`
		ConversationID string `json:"conversation_id"`
		MessageID      string `json:"message_id"`
		RoomID         string `json:"room_id"`
		From           string `json:"from"`
		Name           string `json:"name"`
		Type           string `json:"type"`
		Text           string `json:"text"`
		MediaURL       string `json:"media_url"`
		ReplyBefore    int64  `json:"reply_before"`
		ReceivedAt     int64  `json:"received_at"`
	}
	if err := decodeStrict(data, &wire); err != nil {
		return nil, err
	}
	return &WhatsAppInbound{
		ProviderID:     wire.ProviderID,
		ConversationID: wire.ConversationID,
		MessageID:      wire.MessageID,
		RoomID:         wire.RoomID,
		From:           wire.From,
		Name:           wire.Name,
		Type:           wire.Type,
		Text:           wire.Text,
		MediaURL:       wire.MediaURL,
		ReplyBefore:    unixOrZero(wire.ReplyBefore),
		ReceivedAt:     unixOrZero(wire.ReceivedAt),
	}, nil
}

func decodeWhatsAppTemplateStatus(data json.RawMessage) (*WhatsAppTemplateStatus, error) {
	var wire struct {
		ProviderID string `json:"provider_id"`
		TemplateID string `json:"template_id"`
		Name       string `json:"name"`
		Language   string `json:"language"`
		Category   string `json:"category"`
		Status     string `json:"status"`
	}
	if err := decodeStrict(data, &wire); err != nil {
		return nil, err
	}
	return &WhatsAppTemplateStatus{
		ProviderID: wire.ProviderID,
		TemplateID: wire.TemplateID,
		Name:       wire.Name,
		Language:   wire.Language,
		Category:   wire.Category,
		Status:     wire.Status,
	}, nil
}
