package panmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The procedures for reading what was said to a number and for putting a file
// where a provider can fetch it. History and search need the whatsapp:read
// scope; an upload needs whatsapp:send.
const (
	getWhatsAppHistoryProcedure     = "/panmail.v1.WhatsAppService/GetWhatsAppHistory"
	searchWhatsAppMessagesProcedure = "/panmail.v1.WhatsAppService/SearchWhatsAppMessages"
	uploadWhatsAppMediaProcedure    = "/panmail.v1.WhatsAppService/UploadWhatsAppMedia"
)

var (
	getWhatsAppHistoryCall     = call{procedure: getWhatsAppHistoryProcedure, what: "reading the WhatsApp history", classify: classify}
	searchWhatsAppMessagesCall = call{procedure: searchWhatsAppMessagesProcedure, what: "searching WhatsApp messages", classify: classify}
	uploadWhatsAppMediaCall    = call{procedure: uploadWhatsAppMediaProcedure, what: "uploading the WhatsApp media", classify: classify}
)

// ErrNoWhatsAppNumber reports a history request that named no number.
var ErrNoWhatsAppNumber = errors.New("panmail: a WhatsApp history needs the customer's number")

// The bounds the gateway puts on a search and an upload.
const (
	minWhatsAppSearch      = 2
	maxWhatsAppSearch      = 100
	maxWhatsAppSearchHits  = 100
	maxWhatsAppUploadBytes = 40 << 20
)

// WhatsAppConversation is a customer's chat with one of your numbers.
type WhatsAppConversation struct {
	ID             string
	ProviderID     string
	RoomID         string
	CustomerNumber string
	CustomerName   string
	LastInboundAt  time.Time
	LastMessageAt  time.Time
	LastPreview    string
	Unread         int

	// WindowOpen is whether a free reply is allowed now, until
	// WindowClosesAt — 24 hours after the customer last wrote. Once it is
	// false, only an approved template reaches them: ReplyWhatsApp is
	// refused with ErrWhatsAppWindowClosed.
	WindowOpen     bool
	WindowClosesAt time.Time
}

// WhatsAppHistoryItem is one message to or from a customer: a chat message
// (theirs, or a reply) or a template delivery.
type WhatsAppHistoryItem struct {
	ID string

	// ProviderID is which of your numbers it went through.
	ProviderID string

	// ConversationID is set for a chat message; MessageID for a template
	// delivery, naming the send it belongs to.
	ConversationID string
	MessageID      string

	Direction WhatsAppDirection

	// Type is text, image, document, audio, video, or template.
	Type         string
	Text         string
	MediaURL     string
	TemplateName string

	// Outcome is a template delivery's; unspecified for a chat message.
	Outcome      WhatsAppOutcome
	Status       WhatsAppStatus
	ErrorMessage string
	CreatedAt    time.Time
}

// IsTemplate reports whether the item is a template delivery.
func (i WhatsAppHistoryItem) IsTemplate() bool { return i.Type == "template" }

// WhatsAppHistoryQuery names whose history to read.
type WhatsAppHistoryQuery struct {
	// ProviderID keeps one of your numbers; empty is all of them.
	ProviderID string

	// Number is the customer's number, in international form.
	Number string

	// Query keeps only the messages whose text or template name holds
	// these words.
	Query string
}

// WhatsAppHistory is everything said to and by one number, newest first.
type WhatsAppHistory struct {
	Number       string
	CustomerName string

	// Conversations holds one per number of yours the customer wrote to,
	// with its window state.
	Conversations []WhatsAppConversation
	Items         []WhatsAppHistoryItem
}

// WindowOpen reports whether a free reply can go to the customer through
// providerID now, and until when. With no conversation, or a closed window,
// only a template reaches them.
func (h WhatsAppHistory) WindowOpen(providerID string) (bool, time.Time) {
	for _, c := range h.Conversations {
		if c.ProviderID == providerID && c.WindowOpen {
			return true, c.WindowClosesAt
		}
	}
	return false, time.Time{}
}

// WhatsAppSearchHit is a chat message that matched, with its conversation.
type WhatsAppSearchHit struct {
	Message      WhatsAppChatMessage
	Conversation WhatsAppConversation
}

type whatsAppConversationWire struct {
	ID             string    `json:"id"`
	ProviderID     string    `json:"providerId"`
	RoomID         string    `json:"roomId"`
	CustomerNumber string    `json:"customerNumber"`
	CustomerName   string    `json:"customerName"`
	LastInboundAt  time.Time `json:"lastInboundAt"`
	LastMessageAt  time.Time `json:"lastMessageAt"`
	LastPreview    string    `json:"lastPreview"`
	Unread         int       `json:"unread"`
	WindowOpen     bool      `json:"windowOpen"`
	WindowClosesAt time.Time `json:"windowClosesAt"`
}

func (w *whatsAppConversationWire) conversation() WhatsAppConversation {
	if w == nil {
		return WhatsAppConversation{}
	}
	return WhatsAppConversation(*w)
}

type whatsAppHistoryItemWire struct {
	ID             string    `json:"id"`
	ProviderID     string    `json:"providerId"`
	ConversationID string    `json:"conversationId"`
	MessageID      string    `json:"messageId"`
	Direction      enumName  `json:"direction"`
	Type           string    `json:"type"`
	Text           string    `json:"text"`
	MediaURL       string    `json:"mediaUrl"`
	TemplateName   string    `json:"templateName"`
	Outcome        enumName  `json:"outcome"`
	Status         enumName  `json:"status"`
	ErrorMessage   string    `json:"errorMessage"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (w whatsAppHistoryItemWire) item() WhatsAppHistoryItem {
	direction := WhatsAppDirection(w.Direction)
	if direction == "" {
		direction = WhatsAppDirectionUnspecified
	}
	outcome := WhatsAppOutcome(w.Outcome)
	if outcome == "" {
		outcome = WhatsAppOutcomeUnspecified
	}
	status := WhatsAppStatus(w.Status)
	if status == "" {
		status = WhatsAppStatusUnspecified
	}
	return WhatsAppHistoryItem{
		ID:             w.ID,
		ProviderID:     w.ProviderID,
		ConversationID: w.ConversationID,
		MessageID:      w.MessageID,
		Direction:      direction,
		Type:           w.Type,
		Text:           w.Text,
		MediaURL:       w.MediaURL,
		TemplateName:   w.TemplateName,
		Outcome:        outcome,
		Status:         status,
		ErrorMessage:   w.ErrorMessage,
		CreatedAt:      w.CreatedAt,
	}
}

// WhatsAppHistory reads everything said to and by one customer number —
// template sends with their statuses and failure reasons, the customer's
// messages and your replies — including after the 24-hour window closed.
// Each conversation says whether its window is open, and until when. The key
// needs the whatsapp:read scope. Nothing is retried; reading changes nothing.
func (c *Client) WhatsAppHistory(ctx context.Context, q WhatsAppHistoryQuery) (WhatsAppHistory, error) {
	number := strings.TrimSpace(q.Number)
	if number == "" {
		return WhatsAppHistory{}, ErrNoWhatsAppNumber
	}
	req := map[string]string{"number": number}
	if q.ProviderID != "" {
		req["providerId"] = q.ProviderID
	}
	if query := strings.TrimSpace(q.Query); query != "" {
		req["query"] = query
	}
	body, err := json.Marshal(req)
	if err != nil {
		return WhatsAppHistory{}, fmt.Errorf("panmail: encoding the request failed: %w", err)
	}
	var decoded struct {
		Number        string                     `json:"number"`
		CustomerName  string                     `json:"customerName"`
		Conversations []whatsAppConversationWire `json:"conversations"`
		Items         []whatsAppHistoryItemWire  `json:"items"`
	}
	if err := c.post(ctx, getWhatsAppHistoryCall, body, &decoded); err != nil {
		return WhatsAppHistory{}, err
	}
	out := WhatsAppHistory{
		Number:        decoded.Number,
		CustomerName:  decoded.CustomerName,
		Conversations: make([]WhatsAppConversation, len(decoded.Conversations)),
		Items:         make([]WhatsAppHistoryItem, len(decoded.Items)),
	}
	for i := range decoded.Conversations {
		out.Conversations[i] = decoded.Conversations[i].conversation()
	}
	for i, item := range decoded.Items {
		out.Items[i] = item.item()
	}
	return out, nil
}

// SearchWhatsApp finds chat messages by their words, or by part of a
// customer's name or number, newest first. providerID keeps one of your
// numbers; empty searches all of them. query is 2 to 100 bytes; limit is 1 to
// 100, and 0 means 50. The key needs the whatsapp:read scope.
func (c *Client) SearchWhatsApp(ctx context.Context, providerID, query string, limit int) ([]WhatsAppSearchHit, error) {
	query = strings.TrimSpace(query)
	if n := len(query); n < minWhatsAppSearch || n > maxWhatsAppSearch {
		return nil, fmt.Errorf("panmail: a WhatsApp search is %d to %d bytes, not %d", minWhatsAppSearch, maxWhatsAppSearch, n)
	}
	if limit < 0 || limit > maxWhatsAppSearchHits {
		return nil, fmt.Errorf("panmail: a WhatsApp search returns 1 to %d hits, not %d", maxWhatsAppSearchHits, limit)
	}
	req := map[string]any{"query": query}
	if providerID != "" {
		req["providerId"] = providerID
	}
	if limit > 0 {
		req["pageSize"] = limit
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("panmail: encoding the request failed: %w", err)
	}
	var decoded struct {
		Hits []struct {
			Message      *whatsAppChatMessageWire  `json:"message"`
			Conversation *whatsAppConversationWire `json:"conversation"`
		} `json:"hits"`
	}
	if err := c.post(ctx, searchWhatsAppMessagesCall, body, &decoded); err != nil {
		return nil, err
	}
	out := make([]WhatsAppSearchHit, 0, len(decoded.Hits))
	for _, h := range decoded.Hits {
		if h.Message == nil {
			continue
		}
		out = append(out, WhatsAppSearchHit{Message: h.Message.message(), Conversation: h.Conversation.conversation()})
	}
	return out, nil
}

// UploadWhatsAppMedia puts a file on the provider's own storage and returns
// the URL to send as a media reply's MediaURL or a template's media header.
// Only Qontak keeps files; for Meta and Twilio, which fetch a link
// themselves, the gateway refuses with failed_precondition. A send or reply
// through Qontak with any https link is uploaded the same way by the
// gateway, so this is for a file you hold rather than host. The file is at
// most 40 MiB. The key needs the whatsapp:send scope. It is never asked
// again: a repeat would only store a second copy, but it costs a 40 MiB body.
func (c *Client) UploadWhatsAppMedia(ctx context.Context, providerID, fileName string, content []byte) (string, error) {
	if providerID == "" {
		return "", ErrNoWhatsAppProviderID
	}
	fileName = strings.TrimSpace(fileName)
	if fileName == "" {
		return "", errors.New("panmail: a WhatsApp upload needs a file name")
	}
	if len(content) == 0 {
		return "", errors.New("panmail: a WhatsApp upload needs the file's content")
	}
	if len(content) > maxWhatsAppUploadBytes {
		return "", fmt.Errorf("panmail: a WhatsApp upload is at most %d bytes, not %d", maxWhatsAppUploadBytes, len(content))
	}
	body, err := json.Marshal(struct {
		ProviderID string `json:"providerId"`
		FileName   string `json:"fileName"`
		Content    []byte `json:"content"`
	}{providerID, fileName, content})
	if err != nil {
		return "", fmt.Errorf("panmail: encoding the upload failed: %w", err)
	}
	var decoded struct {
		URL string `json:"url"`
	}
	if err := c.post(ctx, uploadWhatsAppMediaCall, body, &decoded); err != nil {
		return "", err
	}
	if decoded.URL == "" {
		return "", errors.New("panmail: the gateway answered without the uploaded file's URL")
	}
	return decoded.URL, nil
}
