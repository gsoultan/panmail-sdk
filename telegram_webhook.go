package panmail

import (
	"encoding/json"
	"time"
)

// TelegramEvent is the payload of TriggerEventTelegramSent and
// TriggerEventTelegramFailed: what became of a send to one chat.
type TelegramEvent struct {
	// MessageID is the send SendTelegram returned; DeliveryID is this chat's.
	MessageID  string
	DeliveryID string
	BotID      string

	ChatID   string
	ChatName string

	// Type is the send's kind as Telegram names it: "text", "photo",
	// "document", "video", "audio", "voice" or "animation".
	Type string

	// Outcome and Failure are the full names, the same constants a read of
	// the send carries, though the webhook spells them short. Failure is
	// TelegramFailureUnspecified on a sent one.
	Outcome TelegramOutcome
	Failure TelegramFailure

	// TelegramMessageID is the message's id in the chat, once sent.
	TelegramMessageID int64
	Attempts          int
	ErrorMessage      string

	// Metadata is the send's own, as it was sent.
	Metadata map[string]string
}

// TelegramInbound is the payload of TriggerEventTelegramMessageReceived:
// someone writing to one of the tenant's bots, editing what they wrote, or
// pressing one of its inline buttons.
type TelegramInbound struct {
	BotID          string
	ConversationID string

	// MessageID is the gateway's id for this entry of the chat's history.
	MessageID string

	// ChatID is the chat's; ChatType is "private", "group", "supergroup" or
	// "channel", and ChatTitle its title or the person's name.
	ChatID    string
	ChatType  string
	ChatTitle string

	// FromID, FromName and FromUsername are who wrote, where Telegram says.
	FromID       int64
	FromName     string
	FromUsername string

	// Type is "text", "photo", "document" or another Telegram message kind,
	// or "callback" for a button press, whose data is CallbackData.
	Type         string
	Text         string
	CallbackData string

	// TelegramMessageID is the message's id in the chat; for a button press,
	// the id of the message the button was under. ReplyToMessageID is the
	// message this one answers.
	TelegramMessageID int64
	ReplyToMessageID  int64

	// HasFile is a message with a file, which the console or
	// DownloadTelegramFile can fetch for 20 MB or less.
	HasFile  bool
	FileName string
	MimeType string

	// Edited is an edit of a message already received.
	Edited bool

	ReceivedAt time.Time
}

// TelegramChatStatus is the payload of TriggerEventTelegramChatStatus: the
// bot's standing in a chat changed — a person blocked or restarted it, or a
// group added or removed it.
type TelegramChatStatus struct {
	BotID          string
	ConversationID string
	ChatID         string
	ChatType       string
	ChatTitle      string

	// OldStatus and NewStatus are Telegram's: "member", "administrator",
	// "left", "kicked"….
	OldStatus string
	NewStatus string

	// Blocked is the bot no longer able to write here.
	Blocked bool

	ByID   int64
	ByName string

	ChangedAt time.Time
}

func (*TelegramEvent) isWebhookPayload()      {}
func (*TelegramInbound) isWebhookPayload()    {}
func (*TelegramChatStatus) isWebhookPayload() {}

func decodeTelegramEvent(data json.RawMessage) (*TelegramEvent, error) {
	var wire struct {
		MessageID         string            `json:"message_id"`
		DeliveryID        string            `json:"delivery_id"`
		BotID             string            `json:"bot_id"`
		ChatID            string            `json:"chat_id"`
		ChatName          string            `json:"chat_name"`
		Type              string            `json:"type"`
		Outcome           string            `json:"outcome"`
		Failure           string            `json:"failure"`
		TelegramMessageID int64             `json:"telegram_message_id"`
		Attempts          int               `json:"attempts"`
		ErrorMessage      string            `json:"error_message"`
		Metadata          map[string]string `json:"metadata"`
	}
	if err := decodeStrict(data, &wire); err != nil {
		return nil, err
	}
	return &TelegramEvent{
		MessageID:         wire.MessageID,
		DeliveryID:        wire.DeliveryID,
		BotID:             wire.BotID,
		ChatID:            wire.ChatID,
		ChatName:          wire.ChatName,
		Type:              wire.Type,
		Outcome:           TelegramOutcome(fullEnumName("TELEGRAM_OUTCOME_", wire.Outcome)),
		Failure:           TelegramFailure(fullEnumName("TELEGRAM_FAILURE_", wire.Failure)),
		TelegramMessageID: wire.TelegramMessageID,
		Attempts:          wire.Attempts,
		ErrorMessage:      wire.ErrorMessage,
		Metadata:          wire.Metadata,
	}, nil
}

func decodeTelegramInbound(data json.RawMessage) (*TelegramInbound, error) {
	var wire struct {
		BotID             string `json:"bot_id"`
		ConversationID    string `json:"conversation_id"`
		MessageID         string `json:"message_id"`
		ChatID            string `json:"chat_id"`
		ChatType          string `json:"chat_type"`
		ChatTitle         string `json:"chat_title"`
		FromID            int64  `json:"from_id"`
		FromName          string `json:"from_name"`
		FromUsername      string `json:"from_username"`
		Type              string `json:"type"`
		Text              string `json:"text"`
		CallbackData      string `json:"callback_data"`
		TelegramMessageID int64  `json:"telegram_message_id"`
		ReplyToMessageID  int64  `json:"reply_to_message_id"`
		HasFile           bool   `json:"has_file"`
		FileName          string `json:"file_name"`
		MimeType          string `json:"mime_type"`
		Edited            bool   `json:"edited"`
		ReceivedAt        int64  `json:"received_at"`
	}
	if err := decodeStrict(data, &wire); err != nil {
		return nil, err
	}
	return &TelegramInbound{
		BotID:             wire.BotID,
		ConversationID:    wire.ConversationID,
		MessageID:         wire.MessageID,
		ChatID:            wire.ChatID,
		ChatType:          wire.ChatType,
		ChatTitle:         wire.ChatTitle,
		FromID:            wire.FromID,
		FromName:          wire.FromName,
		FromUsername:      wire.FromUsername,
		Type:              wire.Type,
		Text:              wire.Text,
		CallbackData:      wire.CallbackData,
		TelegramMessageID: wire.TelegramMessageID,
		ReplyToMessageID:  wire.ReplyToMessageID,
		HasFile:           wire.HasFile,
		FileName:          wire.FileName,
		MimeType:          wire.MimeType,
		Edited:            wire.Edited,
		ReceivedAt:        unixOrZero(wire.ReceivedAt),
	}, nil
}

func decodeTelegramChatStatus(data json.RawMessage) (*TelegramChatStatus, error) {
	var wire struct {
		BotID          string `json:"bot_id"`
		ConversationID string `json:"conversation_id"`
		ChatID         string `json:"chat_id"`
		ChatType       string `json:"chat_type"`
		ChatTitle      string `json:"chat_title"`
		OldStatus      string `json:"old_status"`
		NewStatus      string `json:"new_status"`
		Blocked        bool   `json:"blocked"`
		ByID           int64  `json:"by_id"`
		ByName         string `json:"by_name"`
		ChangedAt      int64  `json:"changed_at"`
	}
	if err := decodeStrict(data, &wire); err != nil {
		return nil, err
	}
	return &TelegramChatStatus{
		BotID:          wire.BotID,
		ConversationID: wire.ConversationID,
		ChatID:         wire.ChatID,
		ChatType:       wire.ChatType,
		ChatTitle:      wire.ChatTitle,
		OldStatus:      wire.OldStatus,
		NewStatus:      wire.NewStatus,
		Blocked:        wire.Blocked,
		ByID:           wire.ByID,
		ByName:         wire.ByName,
		ChangedAt:      unixOrZero(wire.ChangedAt),
	}, nil
}
