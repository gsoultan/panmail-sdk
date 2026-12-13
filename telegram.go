package panmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The Connect routes for the two TelegramService procedures a sender needs.
// The rest of the service — bots, webhooks, uploads, the report, the inbox —
// is the console's, and a sending key is not meant to reach it.
const (
	sendTelegramProcedure       = "/panmail.v1.TelegramService/SendTelegram"
	getTelegramMessageProcedure = "/panmail.v1.TelegramService/GetTelegramMessage"
)

// maxTelegramIdempotencyKeyLength is the gateway's bound on a Telegram key,
// in bytes.
const maxTelegramIdempotencyKeyLength = 200

// reservedTelegramKeyPrefix marks the keys the gateway makes up for a send
// that named none; it refuses a caller's key that starts with it.
const reservedTelegramKeyPrefix = "auto:"

var (
	// A Telegram send reads its refusals as a WhatsApp send does: already_exists
	// is a reused key, and failed_precondition is Telegram or the bot refusing,
	// never a suppressed recipient.
	sendTelegramCall       = call{procedure: sendTelegramProcedure, what: "the Telegram send", classify: classifyWhatsApp}
	getTelegramMessageCall = call{procedure: getTelegramMessageProcedure, what: "reading the Telegram send", classify: classify}
)

// ErrNoTelegramIdempotencyKey reports a Telegram send without an idempotency
// key. The gateway makes one up when none is given, which would make a repeat
// after an unknown outcome a second post in the chat; this client refuses
// instead.
var ErrNoTelegramIdempotencyKey = errors.New("panmail: a Telegram send needs an idempotency key")

// ErrNoTelegramMessageID reports a read of a Telegram send that named no
// message.
var ErrNoTelegramMessageID = errors.New("panmail: a Telegram message id is required")

// TelegramOutcome is where one chat's delivery stands. Telegram tells a bot
// nothing after it takes a message: there is no delivered or read.
type TelegramOutcome string

const (
	// TelegramOutcomeQueued is every new delivery: SendTelegram returns
	// before Telegram is called.
	TelegramOutcomeQueued TelegramOutcome = "TELEGRAM_OUTCOME_QUEUED"

	// TelegramOutcomeSent is Telegram taking the message into the chat.
	// TelegramMessageID is its id there.
	TelegramOutcomeSent TelegramOutcome = "TELEGRAM_OUTCOME_SENT"

	// TelegramOutcomeRetrying is a temporary error, such as Telegram's
	// flood control; it goes again at NextAttemptAt.
	TelegramOutcomeRetrying TelegramOutcome = "TELEGRAM_OUTCOME_RETRYING"

	// TelegramOutcomeFailed is final. Failure says why.
	TelegramOutcomeFailed TelegramOutcome = "TELEGRAM_OUTCOME_FAILED"

	// TelegramOutcomeUnspecified is protobuf's zero value, never an outcome.
	TelegramOutcomeUnspecified TelegramOutcome = "TELEGRAM_OUTCOME_UNSPECIFIED"
)

// TelegramFailure is why a delivery failed, read from Telegram's answer.
type TelegramFailure string

const (
	// TelegramFailureBlocked is the person blocking the bot.
	TelegramFailureBlocked TelegramFailure = "TELEGRAM_FAILURE_BLOCKED"
	// TelegramFailureChatNotFound is no such chat, or a bot never started
	// there.
	TelegramFailureChatNotFound TelegramFailure = "TELEGRAM_FAILURE_CHAT_NOT_FOUND"
	// TelegramFailureNotAMember is a bot removed from the group or channel,
	// or one that may not post there.
	TelegramFailureNotAMember TelegramFailure = "TELEGRAM_FAILURE_NOT_A_MEMBER"
	// TelegramFailureDeactivated is a deleted account.
	TelegramFailureDeactivated TelegramFailure = "TELEGRAM_FAILURE_DEACTIVATED"
	// TelegramFailureBadRequest is Telegram refusing the message itself.
	TelegramFailureBadRequest TelegramFailure = "TELEGRAM_FAILURE_BAD_REQUEST"
	// TelegramFailureUnauthorized is Telegram refusing the bot's token.
	TelegramFailureUnauthorized TelegramFailure = "TELEGRAM_FAILURE_UNAUTHORIZED"
	// TelegramFailureUnknown is an answer that never came: the gateway does
	// not send again, because that could post the message twice.
	TelegramFailureUnknown TelegramFailure = "TELEGRAM_FAILURE_UNKNOWN"
	// TelegramFailureGaveUp is retries running out.
	TelegramFailureGaveUp TelegramFailure = "TELEGRAM_FAILURE_GAVE_UP"

	// TelegramFailureUnspecified is no failure.
	TelegramFailureUnspecified TelegramFailure = "TELEGRAM_FAILURE_UNSPECIFIED"
)

// TelegramMediaType is what a message carries. TEXT has no file.
type TelegramMediaType string

const (
	TelegramMediaText     TelegramMediaType = "TELEGRAM_MEDIA_TYPE_TEXT"
	TelegramMediaPhoto    TelegramMediaType = "TELEGRAM_MEDIA_TYPE_PHOTO"
	TelegramMediaDocument TelegramMediaType = "TELEGRAM_MEDIA_TYPE_DOCUMENT"
	TelegramMediaVideo    TelegramMediaType = "TELEGRAM_MEDIA_TYPE_VIDEO"
	TelegramMediaAudio    TelegramMediaType = "TELEGRAM_MEDIA_TYPE_AUDIO"
	TelegramMediaVoice    TelegramMediaType = "TELEGRAM_MEDIA_TYPE_VOICE"
	// TelegramMediaAnimation is a GIF or a silent video.
	TelegramMediaAnimation TelegramMediaType = "TELEGRAM_MEDIA_TYPE_ANIMATION"

	// TelegramMediaUnspecified is protobuf's zero value; sent, the gateway
	// reads it as text.
	TelegramMediaUnspecified TelegramMediaType = "TELEGRAM_MEDIA_TYPE_UNSPECIFIED"
)

// TelegramParseMode is how Telegram reads the text's formatting.
type TelegramParseMode string

const (
	TelegramParseHTML       TelegramParseMode = "TELEGRAM_PARSE_MODE_HTML"
	TelegramParseMarkdownV2 TelegramParseMode = "TELEGRAM_PARSE_MODE_MARKDOWN_V2"

	// TelegramParsePlain is protobuf's zero value: the text as typed.
	TelegramParsePlain TelegramParseMode = "TELEGRAM_PARSE_MODE_UNSPECIFIED"
)

// TelegramButton is one button under a message: exactly one of URL and
// CallbackData. A pressed callback button comes back to the bot as
// TriggerEventTelegramMessageReceived.
type TelegramButton struct {
	Text         string
	URL          string
	CallbackData string
}

// TelegramContent is what a message says and carries.
type TelegramContent struct {
	// Type is empty or TelegramMediaText for a text message.
	Type TelegramMediaType

	// Text is the message, up to 4096 characters, or a file's caption, up
	// to 1024.
	Text      string
	ParseMode TelegramParseMode

	// MediaURL is a public https URL Telegram fetches; MediaID is a file the
	// console uploaded. A file type needs one of the two.
	MediaURL string
	MediaID  string

	// Buttons is up to 10 rows of up to 8 buttons.
	Buttons [][]TelegramButton

	// Silent arrives without a sound; ProtectContent cannot be forwarded or
	// saved; DisableLinkPreview shows no preview of a text's first link.
	Silent             bool
	ProtectContent     bool
	DisableLinkPreview bool
}

// TelegramRecipient is one chat to send to.
type TelegramRecipient struct {
	// ChatID is the chat's numeric id — a person's user id for a private
	// chat, a negative id for a group — or @username for a public channel
	// or group. A person has to have started the bot first.
	ChatID string

	// Name is a label for the report; Telegram does not see it.
	Name string
}

// Telegram is one message sent through a bot to one chat or many.
type Telegram struct {
	// BotID is the gateway's bot to send through.
	BotID string

	// IdempotencyKey is required, at most 200 bytes, and must not start
	// with "auto:". The gateway answers a repeat with the same key and the
	// same send with the first send's result, and with an
	// IdempotencyKeyConflictError when the send differs.
	IdempotencyKey string

	Recipients []TelegramRecipient
	Content    TelegramContent

	// Name is for finding the send later.
	Name string

	// Metadata is yours, echoed back in every webhook for this send.
	Metadata map[string]string
}

// TelegramDelivery is one chat of a send, as the gateway has it now.
type TelegramDelivery struct {
	ID        string
	MessageID string
	BotID     string

	ChatID   string
	ChatName string

	Outcome TelegramOutcome
	Failure TelegramFailure

	Attempts int

	// NextAttemptAt is when a queued or retrying delivery is due.
	NextAttemptAt time.Time

	// TelegramMessageID is the message's id in its chat, once sent.
	TelegramMessageID int64

	HTTPStatus   int
	ErrorMessage string

	SentAt    time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TelegramMessage is a send as the gateway has it now.
type TelegramMessage struct {
	ID             string
	BotID          string
	IdempotencyKey string
	Name           string

	// Content is what was sent. For an uploaded file, MediaID is empty and
	// FileName is the file's name.
	Content  TelegramContent
	FileName string

	// Recipients is how many chats the send has.
	Recipients int

	Metadata  map[string]string
	CreatedAt time.Time

	// Deliveries is the first deliveries of the send.
	Deliveries []TelegramDelivery
}

// TelegramResult is what SendTelegram queued.
type TelegramResult struct {
	Message TelegramMessage

	// Duplicate is a repeat of an earlier send with the same key: nothing
	// new was queued, and this is the first send's result.
	Duplicate bool
}

// SendTelegram queues a message to every chat and returns once the gateway
// has it stored; each delivery starts TelegramOutcomeQueued. What became of
// each chat arrives later through the TELEGRAM_* webhooks, or through
// TelegramMessage.
//
// The key needs the telegram:send scope. An error is a refusal — see
// IdempotencyKeyConflictError and AuthError; anything else keeps its code as
// an *APIError — or the transport error underneath. A send whose outcome is
// unknown is asked again only when the client was built with
// WithTransportRetries; every send carries a key, so the repeat finds the
// first one rather than posting a second.
func (c *Client) SendTelegram(ctx context.Context, send Telegram) (TelegramResult, error) {
	req, err := send.request()
	if err != nil {
		return TelegramResult{}, err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return TelegramResult{}, fmt.Errorf("panmail: encoding the Telegram send failed: %w", err)
	}

	retries := 0
	for {
		var decoded struct {
			Message   *telegramMessageWire `json:"message"`
			Duplicate bool                 `json:"duplicate"`
		}
		err := c.post(ctx, sendTelegramCall, body, &decoded)
		if err == nil {
			if decoded.Message == nil {
				return TelegramResult{}, errors.New("panmail: the gateway answered without the Telegram send")
			}
			return TelegramResult{Message: decoded.Message.message(), Duplicate: decoded.Duplicate}, nil
		}
		if retries >= c.opts.transportRetries || ctx.Err() != nil || !unknownOutcome(err) {
			return TelegramResult{}, err
		}
		if sleepErr := sleep(ctx, transportBackoff(retries)); sleepErr != nil {
			return TelegramResult{}, errors.Join(err, sleepErr)
		}
		retries++
	}
}

// TelegramMessage reads a send back: its deliveries as they stand now. The
// key needs the telegram:read scope. An unknown id is an *APIError with the
// code not_found. Nothing is retried; reading changes nothing.
func (c *Client) TelegramMessage(ctx context.Context, messageID string) (TelegramMessage, error) {
	if messageID == "" {
		return TelegramMessage{}, ErrNoTelegramMessageID
	}
	body, err := json.Marshal(map[string]string{"id": messageID})
	if err != nil {
		return TelegramMessage{}, fmt.Errorf("panmail: encoding the request failed: %w", err)
	}
	var decoded struct {
		Message *telegramMessageWire `json:"message"`
	}
	if err := c.post(ctx, getTelegramMessageCall, body, &decoded); err != nil {
		return TelegramMessage{}, err
	}
	if decoded.Message == nil {
		return TelegramMessage{}, errors.New("panmail: the gateway answered without the Telegram send")
	}
	return decoded.Message.message(), nil
}

// sendTelegramRequest is SendTelegramRequest in protobuf JSON.
type sendTelegramRequest struct {
	BotID          string              `json:"botId"`
	Recipients     []telegramRecipient `json:"recipients"`
	Content        telegramContentWire `json:"content"`
	Name           string              `json:"name,omitempty"`
	IdempotencyKey string              `json:"idempotencyKey"`
	Metadata       map[string]string   `json:"metadata,omitempty"`
}

type telegramRecipient struct {
	ChatID string `json:"chatId"`
	Name   string `json:"name,omitempty"`
}

type telegramButtonWire struct {
	Text         string `json:"text"`
	URL          string `json:"url,omitempty"`
	CallbackData string `json:"callbackData,omitempty"`
}

type telegramButtonRowWire struct {
	Buttons []telegramButtonWire `json:"buttons"`
}

// telegramContentWire is TelegramContent in protobuf JSON, both ways: the
// enums are names, and protobuf JSON leaves a zero value out.
type telegramContentWire struct {
	Type               enumName                `json:"type,omitempty"`
	Text               string                  `json:"text,omitempty"`
	ParseMode          enumName                `json:"parseMode,omitempty"`
	MediaURL           string                  `json:"mediaUrl,omitempty"`
	MediaID            string                  `json:"mediaId,omitempty"`
	Buttons            []telegramButtonRowWire `json:"buttons,omitempty"`
	Silent             bool                    `json:"silent,omitempty"`
	ProtectContent     bool                    `json:"protectContent,omitempty"`
	DisableLinkPreview bool                    `json:"disableLinkPreview,omitempty"`
}

func (t Telegram) request() (*sendTelegramRequest, error) {
	if err := checkTelegramKey(t.IdempotencyKey); err != nil {
		return nil, err
	}
	if t.BotID == "" {
		return nil, errors.New("panmail: a Telegram send needs a bot id")
	}
	if len(t.Recipients) == 0 {
		return nil, errors.New("panmail: a Telegram send needs at least one recipient")
	}
	content, err := t.Content.wire()
	if err != nil {
		return nil, err
	}
	req := &sendTelegramRequest{
		BotID:          t.BotID,
		Content:        content,
		Name:           t.Name,
		IdempotencyKey: t.IdempotencyKey,
		Metadata:       t.Metadata,
	}
	for _, r := range t.Recipients {
		if strings.TrimSpace(r.ChatID) == "" {
			return nil, errors.New("panmail: every Telegram recipient needs a chat id")
		}
		req.Recipients = append(req.Recipients, telegramRecipient(r))
	}
	return req, nil
}

func checkTelegramKey(key string) error {
	switch {
	case key == "":
		return ErrNoTelegramIdempotencyKey
	case len(key) > maxTelegramIdempotencyKeyLength:
		return fmt.Errorf("panmail: a Telegram idempotency key is %d bytes; the gateway takes at most %d",
			len(key), maxTelegramIdempotencyKeyLength)
	case strings.HasPrefix(key, reservedTelegramKeyPrefix):
		return fmt.Errorf("panmail: a Telegram idempotency key cannot start with %q", reservedTelegramKeyPrefix)
	}
	return nil
}

func (c TelegramContent) wire() (telegramContentWire, error) {
	kind := c.Type
	switch kind {
	case "", TelegramMediaUnspecified:
		kind = TelegramMediaText
	case TelegramMediaText, TelegramMediaPhoto, TelegramMediaDocument, TelegramMediaVideo,
		TelegramMediaAudio, TelegramMediaVoice, TelegramMediaAnimation:
	default:
		return telegramContentWire{}, fmt.Errorf("panmail: %q is not a Telegram media type", c.Type)
	}
	parse := c.ParseMode
	switch parse {
	case "", TelegramParsePlain:
		parse = ""
	case TelegramParseHTML, TelegramParseMarkdownV2:
	default:
		return telegramContentWire{}, fmt.Errorf("panmail: %q is not a Telegram parse mode", c.ParseMode)
	}
	if kind == TelegramMediaText && strings.TrimSpace(c.Text) == "" {
		return telegramContentWire{}, errors.New("panmail: a Telegram text message needs text")
	}
	if kind != TelegramMediaText && (c.MediaURL == "") == (c.MediaID == "") {
		return telegramContentWire{}, errors.New("panmail: a Telegram file needs a media URL or a media id, not both")
	}
	out := telegramContentWire{
		Type:               enumName(kind),
		Text:               c.Text,
		ParseMode:          enumName(parse),
		MediaURL:           c.MediaURL,
		MediaID:            c.MediaID,
		Silent:             c.Silent,
		ProtectContent:     c.ProtectContent,
		DisableLinkPreview: c.DisableLinkPreview,
	}
	for _, row := range c.Buttons {
		wireRow := telegramButtonRowWire{Buttons: make([]telegramButtonWire, 0, len(row))}
		for _, b := range row {
			if (b.URL == "") == (b.CallbackData == "") {
				return telegramContentWire{}, errors.New("panmail: a Telegram button needs a URL or callback data, not both")
			}
			wireRow.Buttons = append(wireRow.Buttons, telegramButtonWire(b))
		}
		out.Buttons = append(out.Buttons, wireRow)
	}
	return out, nil
}

func (w telegramContentWire) content() TelegramContent {
	kind := TelegramMediaType(w.Type)
	if kind == "" {
		kind = TelegramMediaUnspecified
	}
	parse := TelegramParseMode(w.ParseMode)
	if parse == "" {
		parse = TelegramParsePlain
	}
	out := TelegramContent{
		Type:               kind,
		Text:               w.Text,
		ParseMode:          parse,
		MediaURL:           w.MediaURL,
		MediaID:            w.MediaID,
		Silent:             w.Silent,
		ProtectContent:     w.ProtectContent,
		DisableLinkPreview: w.DisableLinkPreview,
	}
	for _, row := range w.Buttons {
		buttons := make([]TelegramButton, 0, len(row.Buttons))
		for _, b := range row.Buttons {
			buttons = append(buttons, TelegramButton(b))
		}
		out.Buttons = append(out.Buttons, buttons)
	}
	return out
}

// telegramMessageWire is TelegramMessage in protobuf JSON. Its int32 fields
// are numbers; protobuf JSON leaves a zero value out.
type telegramMessageWire struct {
	ID             string                 `json:"id"`
	BotID          string                 `json:"botId"`
	IdempotencyKey string                 `json:"idempotencyKey"`
	Name           string                 `json:"name"`
	Content        telegramContentWire    `json:"content"`
	FileName       string                 `json:"fileName"`
	Recipients     int                    `json:"recipients"`
	Metadata       map[string]string      `json:"metadata"`
	CreatedAt      time.Time              `json:"createdAt"`
	Deliveries     []telegramDeliveryWire `json:"deliveries"`
}

// telegramDeliveryWire is TelegramDelivery in protobuf JSON. Its one int64,
// telegramMessageId, is int64Text.
type telegramDeliveryWire struct {
	ID                string    `json:"id"`
	MessageID         string    `json:"messageId"`
	BotID             string    `json:"botId"`
	ChatID            string    `json:"chatId"`
	ChatName          string    `json:"chatName"`
	Outcome           enumName  `json:"outcome"`
	Failure           enumName  `json:"failure"`
	Attempts          int       `json:"attempts"`
	NextAttemptAt     time.Time `json:"nextAttemptAt"`
	TelegramMessageID int64Text `json:"telegramMessageId"`
	HTTPStatus        int       `json:"httpStatus"`
	ErrorMessage      string    `json:"errorMessage"`
	SentAt            time.Time `json:"sentAt"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (m *telegramMessageWire) message() TelegramMessage {
	out := TelegramMessage{
		ID:             m.ID,
		BotID:          m.BotID,
		IdempotencyKey: m.IdempotencyKey,
		Name:           m.Name,
		Content:        m.Content.content(),
		FileName:       m.FileName,
		Recipients:     m.Recipients,
		Metadata:       m.Metadata,
		CreatedAt:      m.CreatedAt,
		Deliveries:     make([]TelegramDelivery, 0, len(m.Deliveries)),
	}
	for _, d := range m.Deliveries {
		out.Deliveries = append(out.Deliveries, d.delivery())
	}
	return out
}

func (d telegramDeliveryWire) delivery() TelegramDelivery {
	outcome := TelegramOutcome(d.Outcome)
	if outcome == "" {
		outcome = TelegramOutcomeUnspecified
	}
	failure := TelegramFailure(d.Failure)
	if failure == "" {
		failure = TelegramFailureUnspecified
	}
	return TelegramDelivery{
		ID:                d.ID,
		MessageID:         d.MessageID,
		BotID:             d.BotID,
		ChatID:            d.ChatID,
		ChatName:          d.ChatName,
		Outcome:           outcome,
		Failure:           failure,
		Attempts:          d.Attempts,
		NextAttemptAt:     d.NextAttemptAt,
		TelegramMessageID: int64(d.TelegramMessageID),
		HTTPStatus:        d.HTTPStatus,
		ErrorMessage:      d.ErrorMessage,
		SentAt:            d.SentAt,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

// int64Text reads an int64 from protobuf JSON, which writes one as a decimal
// string and accepts a bare number too. A value that is neither fails the
// decode rather than reading as zero: a zero message id would look like a
// message Telegram never took.
type int64Text int64

func (n *int64Text) UnmarshalJSON(data []byte) error {
	text := string(data)
	var quoted string
	if err := json.Unmarshal(data, &quoted); err == nil {
		text = quoted
	}
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return fmt.Errorf("an int64 is a decimal string or a number, not %s", data)
	}
	*n = int64Text(v)
	return nil
}
