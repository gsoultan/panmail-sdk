package panmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// The Connect routes for the three TelegramService procedures a sender needs.
// The rest of the service — bots, the report, the inbox — is the console's,
// and a sending key is not meant to reach it.
const (
	sendTelegramProcedure        = "/panmail.v1.TelegramService/SendTelegram"
	getTelegramMessageProcedure  = "/panmail.v1.TelegramService/GetTelegramMessage"
	uploadTelegramMediaProcedure = "/panmail.v1.TelegramService/UploadTelegramMedia"
)

// Gateway bounds a Telegram send is checked against before it leaves.
const (
	maxTelegramIdempotencyKeyLength = 200
	maxTelegramRecipients           = 10_000

	// MaxTelegramUpload is the most UploadTelegramMedia takes, in bytes: the
	// gateway's request limit, with room for the rest of the request. Give a
	// larger file as a MediaURL instead.
	MaxTelegramUpload = 35 << 20
)

var (
	sendTelegramCall        = call{procedure: sendTelegramProcedure, what: "the Telegram send", classify: classifyTelegram}
	getTelegramMessageCall  = call{procedure: getTelegramMessageProcedure, what: "reading the Telegram send", classify: classify}
	uploadTelegramMediaCall = call{procedure: uploadTelegramMediaProcedure, what: "the Telegram upload", classify: classify}
)

// ErrNoTelegramIdempotencyKey reports a Telegram send without an idempotency
// key. The gateway makes one up when none is given, which would make a repeat
// after an unknown outcome a second send; this client refuses instead.
var ErrNoTelegramIdempotencyKey = errors.New("panmail: a Telegram send needs an idempotency key")

// ErrNoTelegramMessageID reports a read of a Telegram send that named no
// message.
var ErrNoTelegramMessageID = errors.New("panmail: a Telegram message id is required")

// TelegramMediaType is what a Telegram send is: text, or a file of a kind.
type TelegramMediaType string

const (
	TelegramText      TelegramMediaType = "TELEGRAM_MEDIA_TYPE_TEXT"
	TelegramPhoto     TelegramMediaType = "TELEGRAM_MEDIA_TYPE_PHOTO"
	TelegramDocument  TelegramMediaType = "TELEGRAM_MEDIA_TYPE_DOCUMENT"
	TelegramVideo     TelegramMediaType = "TELEGRAM_MEDIA_TYPE_VIDEO"
	TelegramAudio     TelegramMediaType = "TELEGRAM_MEDIA_TYPE_AUDIO"
	TelegramVoice     TelegramMediaType = "TELEGRAM_MEDIA_TYPE_VOICE"
	TelegramAnimation TelegramMediaType = "TELEGRAM_MEDIA_TYPE_ANIMATION"

	// TelegramMediaTypeUnspecified is protobuf's zero value. Sent, the
	// gateway refuses it.
	TelegramMediaTypeUnspecified TelegramMediaType = "TELEGRAM_MEDIA_TYPE_UNSPECIFIED"
)

// TelegramParseMode is how Telegram reads the text's markup.
type TelegramParseMode string

const (
	// TelegramPlain is the text as typed. It is the zero value: empty sends it.
	TelegramPlain      TelegramParseMode = "TELEGRAM_PARSE_MODE_UNSPECIFIED"
	TelegramHTML       TelegramParseMode = "TELEGRAM_PARSE_MODE_HTML"
	TelegramMarkdownV2 TelegramParseMode = "TELEGRAM_PARSE_MODE_MARKDOWN_V2"
)

// TelegramOutcome is what became of a send to one chat.
type TelegramOutcome string

const (
	// TelegramOutcomeQueued is every new delivery: SendTelegram returns
	// before Telegram is called.
	TelegramOutcomeQueued TelegramOutcome = "TELEGRAM_OUTCOME_QUEUED"

	// TelegramOutcomeSent is Telegram taking the message for the chat. Bots
	// get no delivery or read receipts, so nothing comes after it.
	TelegramOutcomeSent TelegramOutcome = "TELEGRAM_OUTCOME_SENT"

	// TelegramOutcomeRetrying is Telegram busy or unreachable before the
	// request left; it goes again at NextAttemptAt.
	TelegramOutcomeRetrying TelegramOutcome = "TELEGRAM_OUTCOME_RETRYING"

	// TelegramOutcomeFailed is final; the delivery's Failure says why.
	TelegramOutcomeFailed TelegramOutcome = "TELEGRAM_OUTCOME_FAILED"

	// TelegramOutcomeUnspecified is protobuf's zero value, never an outcome.
	TelegramOutcomeUnspecified TelegramOutcome = "TELEGRAM_OUTCOME_UNSPECIFIED"
)

// TelegramFailure is why a failed delivery failed.
type TelegramFailure string

const (
	// TelegramFailureBlocked is the person blocking the bot, or the bot
	// removed from the group. TELEGRAM_CHAT_STATUS reports it too.
	TelegramFailureBlocked      TelegramFailure = "TELEGRAM_FAILURE_BLOCKED"
	TelegramFailureChatNotFound TelegramFailure = "TELEGRAM_FAILURE_CHAT_NOT_FOUND"
	TelegramFailureNotAMember   TelegramFailure = "TELEGRAM_FAILURE_NOT_A_MEMBER"
	TelegramFailureDeactivated  TelegramFailure = "TELEGRAM_FAILURE_DEACTIVATED"
	TelegramFailureBadRequest   TelegramFailure = "TELEGRAM_FAILURE_BAD_REQUEST"

	// TelegramFailureUnauthorized is Telegram refusing the bot's token; the
	// bot is paused until it is fixed.
	TelegramFailureUnauthorized TelegramFailure = "TELEGRAM_FAILURE_UNAUTHORIZED"

	// TelegramFailureUnknown is a call cut off midway: it may have gone out,
	// and the gateway will not risk sending it twice.
	TelegramFailureUnknown TelegramFailure = "TELEGRAM_FAILURE_UNKNOWN"

	// TelegramFailureGaveUp is the retries running out.
	TelegramFailureGaveUp TelegramFailure = "TELEGRAM_FAILURE_GAVE_UP"

	// TelegramFailureUnspecified is no failure: the delivery has not failed.
	TelegramFailureUnspecified TelegramFailure = "TELEGRAM_FAILURE_UNSPECIFIED"
)

// TelegramRecipient is one chat to send to.
type TelegramRecipient struct {
	// ChatID is a numeric chat id (negative for a group or channel), or a
	// public channel's @username. A person must have pressed Start on the bot
	// before it can write to them.
	ChatID string

	// Name is yours, for the report.
	Name string
}

// TelegramButton is one inline button under the message. Exactly one of URL
// and CallbackData is set: a link, or data that comes back to you in a
// TELEGRAM_MESSAGE_RECEIVED webhook of type "callback" when it is pressed.
type TelegramButton struct {
	Text         string
	URL          string
	CallbackData string
}

// Telegram is one message to one chat or many.
type Telegram struct {
	// BotID is the bot to send from.
	BotID string

	// IdempotencyKey is required, at most 200 bytes, and may not start with
	// "auto:". The gateway answers a repeat with the same key and the same
	// send with the first send's result, and with an
	// IdempotencyKeyConflictError when the send differs.
	IdempotencyKey string

	Recipients []TelegramRecipient

	// Type is what it is. Empty is TelegramText.
	Type TelegramMediaType

	// Text is the message, or a file's caption. ParseMode is how Telegram
	// reads its markup; empty is plain.
	Text      string
	ParseMode TelegramParseMode

	// A file is either MediaID, from UploadTelegramMedia, or MediaURL, an
	// https link Telegram fetches itself.
	MediaID  string
	MediaURL string

	// Buttons are rows of inline buttons.
	Buttons [][]TelegramButton

	// Silent arrives without a sound. ProtectContent stops forwarding and
	// saving. DisableLinkPreview drops a text's link preview.
	Silent             bool
	ProtectContent     bool
	DisableLinkPreview bool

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

	// TelegramMessageID is Telegram's id of the message in the chat.
	TelegramMessageID int64

	HTTPStatus   int
	ErrorMessage string

	SentAt    time.Time
	CreatedAt time.Time
	UpdatedAt time.Time

	// Responses is what the provider answered about this delivery: at most one
	// of each kind, the newest. Only TelegramMessage fills it.
	Responses []ProviderResponse
}

// TelegramMessage is a send as the gateway has it now.
type TelegramMessage struct {
	ID             string
	BotID          string
	IdempotencyKey string
	Name           string

	Type      TelegramMediaType
	Text      string
	ParseMode TelegramParseMode
	MediaID   string
	MediaURL  string
	FileName  string

	// Recipients is how many chats the send has.
	Recipients int

	Metadata  map[string]string
	CreatedAt time.Time

	// Deliveries are the send's first 100 chats.
	Deliveries []TelegramDelivery
}

// TelegramResult is what SendTelegram queued.
type TelegramResult struct {
	Message TelegramMessage

	// Duplicate is a repeat of an earlier send with the same key: nothing
	// new was queued, and this is the first send's result.
	Duplicate bool
}

// TelegramMedia is a file UploadTelegramMedia stored, to send by its ID for
// the next seven days.
type TelegramMedia struct {
	ID   string
	Size int64
}

// SendTelegram queues a message and returns once the gateway has it stored.
// Every delivery starts TelegramOutcomeQueued; what became of each chat
// arrives later through the TELEGRAM_SENT and TELEGRAM_FAILED webhooks.
//
// The key needs the telegram:send scope. An error is a refusal — see
// IdempotencyKeyConflictError and AuthError; anything else keeps its code as
// an *APIError (the send never calls Telegram inline, so a
// failed_precondition is never a suppressed recipient) — or the transport
// error underneath. A send whose outcome is unknown is asked again only when
// the client was built with WithTransportRetries; every send carries a key,
// so the repeat finds the first one rather than sending a second.
func (c *Client) SendTelegram(ctx context.Context, send Telegram) (TelegramResult, error) {
	req, err := send.request()
	if err != nil {
		return TelegramResult{}, invalidMessage(err)
	}
	body, err := json.Marshal(req)
	if err != nil {
		return TelegramResult{}, invalidMessage(fmt.Errorf("panmail: encoding the Telegram send failed: %w", err))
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

// UploadTelegramMedia stores a file with the gateway for botID, to send by
// the returned ID: the file goes to Telegram once, however many chats the
// send has. contentType may be empty; the gateway reads it from fileName.
// content is at most MaxTelegramUpload bytes, and a photo at most 10 MB.
//
// The key needs the telegram:send scope. Nothing is retried: a repeat after
// an unknown outcome would store the file twice.
func (c *Client) UploadTelegramMedia(ctx context.Context, botID, fileName, contentType string, content []byte) (TelegramMedia, error) {
	switch {
	case botID == "":
		return TelegramMedia{}, errors.New("panmail: a Telegram upload needs a bot id")
	case fileName == "":
		return TelegramMedia{}, errors.New("panmail: a Telegram upload needs a file name")
	case len(content) == 0:
		return TelegramMedia{}, errors.New("panmail: a Telegram upload needs the file's content")
	case len(content) > MaxTelegramUpload:
		return TelegramMedia{}, fmt.Errorf("panmail: the file is %d bytes; an upload takes at most %d, send a MediaURL instead",
			len(content), MaxTelegramUpload)
	}
	// content marshals as base64, which is protobuf JSON's bytes.
	body, err := json.Marshal(struct {
		BotID       string `json:"botId"`
		FileName    string `json:"fileName"`
		ContentType string `json:"contentType,omitempty"`
		Content     []byte `json:"content"`
	}{botID, fileName, contentType, content})
	if err != nil {
		return TelegramMedia{}, fmt.Errorf("panmail: encoding the upload failed: %w", err)
	}
	var decoded struct {
		MediaID string     `json:"mediaId"`
		Size    int64Value `json:"size"`
	}
	if err := c.post(ctx, uploadTelegramMediaCall, body, &decoded); err != nil {
		return TelegramMedia{}, err
	}
	if decoded.MediaID == "" {
		return TelegramMedia{}, errors.New("panmail: the gateway answered without the uploaded file's id")
	}
	return TelegramMedia{ID: decoded.MediaID, Size: int64(decoded.Size)}, nil
}

// classifyTelegram is the Telegram send's reading of a refusal: already_exists
// is a reused key. Nothing on this procedure is a suppressed recipient, so a
// failed_precondition is left an *APIError rather than read as one.
func classifyTelegram(apiErr *APIError, header http.Header) error {
	if effectiveCode(apiErr) == codeAlreadyExists {
		return &IdempotencyKeyConflictError{err: apiErr}
	}
	return classify(apiErr, header)
}

// int64Value is a protobuf JSON int64: a string on the wire, though a
// number is read too.
type int64Value int64

func (v *int64Value) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		*v = int64Value(n)
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	*v = int64Value(n)
	return nil
}

// sendTelegramRequest is SendTelegramRequest in protobuf JSON.
type sendTelegramRequest struct {
	BotID          string              `json:"botId"`
	Recipients     []telegramRecipient `json:"recipients"`
	Content        telegramContent     `json:"content"`
	Name           string              `json:"name,omitempty"`
	IdempotencyKey string              `json:"idempotencyKey"`
	Metadata       map[string]string   `json:"metadata,omitempty"`
}

type telegramRecipient struct {
	ChatID string `json:"chatId"`
	Name   string `json:"name,omitempty"`
}

type telegramContent struct {
	Type               TelegramMediaType   `json:"type"`
	Text               string              `json:"text,omitempty"`
	ParseMode          TelegramParseMode   `json:"parseMode,omitempty"`
	MediaURL           string              `json:"mediaUrl,omitempty"`
	MediaID            string              `json:"mediaId,omitempty"`
	Buttons            []telegramButtonRow `json:"buttons,omitempty"`
	Silent             bool                `json:"silent,omitempty"`
	ProtectContent     bool                `json:"protectContent,omitempty"`
	DisableLinkPreview bool                `json:"disableLinkPreview,omitempty"`
}

type telegramButtonRow struct {
	Buttons []telegramButton `json:"buttons"`
}

type telegramButton struct {
	Text         string `json:"text"`
	URL          string `json:"url,omitempty"`
	CallbackData string `json:"callbackData,omitempty"`
}

func (t Telegram) request() (*sendTelegramRequest, error) {
	if t.IdempotencyKey == "" {
		return nil, ErrNoTelegramIdempotencyKey
	}
	if len(t.IdempotencyKey) > maxTelegramIdempotencyKeyLength {
		return nil, fmt.Errorf("panmail: a Telegram idempotency key is %d bytes; the gateway takes at most %d",
			len(t.IdempotencyKey), maxTelegramIdempotencyKeyLength)
	}
	if len(t.IdempotencyKey) >= 5 && t.IdempotencyKey[:5] == "auto:" {
		return nil, errors.New(`panmail: a Telegram idempotency key may not start with "auto:"; the gateway keeps those for its own`)
	}
	if t.BotID == "" {
		return nil, errors.New("panmail: a Telegram send needs a bot id")
	}
	if len(t.Recipients) == 0 {
		return nil, errors.New("panmail: a Telegram send needs at least one chat")
	}
	if len(t.Recipients) > maxTelegramRecipients {
		return nil, fmt.Errorf("panmail: a Telegram send has %d chats; the gateway takes at most %d",
			len(t.Recipients), maxTelegramRecipients)
	}

	kind := t.Type
	switch kind {
	case "":
		kind = TelegramText
	case TelegramText, TelegramPhoto, TelegramDocument, TelegramVideo, TelegramAudio, TelegramVoice, TelegramAnimation:
	default:
		return nil, fmt.Errorf("panmail: %q is not a Telegram media type", t.Type)
	}
	switch t.ParseMode {
	case "", TelegramPlain, TelegramHTML, TelegramMarkdownV2:
	default:
		return nil, fmt.Errorf("panmail: %q is not a Telegram parse mode", t.ParseMode)
	}
	if kind == TelegramText {
		if t.Text == "" {
			return nil, errors.New("panmail: a Telegram text send needs its text")
		}
		if t.MediaID != "" || t.MediaURL != "" {
			return nil, errors.New("panmail: a Telegram text send carries no file; set Type for one")
		}
	} else {
		if (t.MediaID == "") == (t.MediaURL == "") {
			return nil, errors.New("panmail: a Telegram file send needs exactly one of MediaID and MediaURL")
		}
		if t.DisableLinkPreview {
			return nil, errors.New("panmail: DisableLinkPreview is for a text send")
		}
	}

	req := &sendTelegramRequest{
		BotID:          t.BotID,
		Name:           t.Name,
		IdempotencyKey: t.IdempotencyKey,
		Metadata:       t.Metadata,
		Content: telegramContent{
			Type:               kind,
			Text:               t.Text,
			MediaURL:           t.MediaURL,
			MediaID:            t.MediaID,
			Silent:             t.Silent,
			ProtectContent:     t.ProtectContent,
			DisableLinkPreview: t.DisableLinkPreview,
		},
	}
	if t.ParseMode != TelegramPlain {
		req.Content.ParseMode = t.ParseMode
	}
	for _, r := range t.Recipients {
		if r.ChatID == "" {
			return nil, errors.New("panmail: every Telegram recipient needs a chat id")
		}
		req.Recipients = append(req.Recipients, telegramRecipient(r))
	}
	for _, row := range t.Buttons {
		if len(row) == 0 {
			return nil, errors.New("panmail: a Telegram button row needs at least one button")
		}
		wire := telegramButtonRow{Buttons: make([]telegramButton, 0, len(row))}
		for _, b := range row {
			if b.Text == "" || (b.URL == "") == (b.CallbackData == "") {
				return nil, errors.New("panmail: a Telegram button needs its text and exactly one of URL and CallbackData")
			}
			wire.Buttons = append(wire.Buttons, telegramButton(b))
		}
		req.Content.Buttons = append(req.Content.Buttons, wire)
	}
	return req, nil
}

// telegramMessageWire is TelegramMessage in protobuf JSON. Its int64 fields
// are strings; protobuf JSON leaves a zero value out.
type telegramMessageWire struct {
	ID             string `json:"id"`
	BotID          string `json:"botId"`
	IdempotencyKey string `json:"idempotencyKey"`
	Name           string `json:"name"`
	Content        struct {
		Type      enumName `json:"type"`
		Text      string   `json:"text"`
		ParseMode enumName `json:"parseMode"`
		MediaURL  string   `json:"mediaUrl"`
		MediaID   string   `json:"mediaId"`
	} `json:"content"`
	FileName   string                 `json:"fileName"`
	Recipients int                    `json:"recipients"`
	Metadata   map[string]string      `json:"metadata"`
	CreatedAt  time.Time              `json:"createdAt"`
	Deliveries []telegramDeliveryWire `json:"deliveries"`
}

type telegramDeliveryWire struct {
	ID                string                 `json:"id"`
	MessageID         string                 `json:"messageId"`
	BotID             string                 `json:"botId"`
	ChatID            string                 `json:"chatId"`
	ChatName          string                 `json:"chatName"`
	Outcome           enumName               `json:"outcome"`
	Failure           enumName               `json:"failure"`
	Attempts          int                    `json:"attempts"`
	NextAttemptAt     time.Time              `json:"nextAttemptAt"`
	TelegramMessageID int64Value             `json:"telegramMessageId"`
	HTTPStatus        int                    `json:"httpStatus"`
	ErrorMessage      string                 `json:"errorMessage"`
	SentAt            time.Time              `json:"sentAt"`
	CreatedAt         time.Time              `json:"createdAt"`
	UpdatedAt         time.Time              `json:"updatedAt"`
	Responses         []providerResponseWire `json:"responses"`
}

func orName[T ~string](v enumName, zero T) T {
	if v == "" {
		return zero
	}
	return T(v)
}

func (m *telegramMessageWire) message() TelegramMessage {
	out := TelegramMessage{
		ID:             m.ID,
		BotID:          m.BotID,
		IdempotencyKey: m.IdempotencyKey,
		Name:           m.Name,
		Type:           orName(m.Content.Type, TelegramMediaTypeUnspecified),
		Text:           m.Content.Text,
		ParseMode:      orName(m.Content.ParseMode, TelegramPlain),
		MediaID:        m.Content.MediaID,
		MediaURL:       m.Content.MediaURL,
		FileName:       m.FileName,
		Recipients:     m.Recipients,
		Metadata:       m.Metadata,
		CreatedAt:      m.CreatedAt,
		Deliveries:     make([]TelegramDelivery, 0, len(m.Deliveries)),
	}
	for _, d := range m.Deliveries {
		out.Deliveries = append(out.Deliveries, TelegramDelivery{
			ID:                d.ID,
			MessageID:         d.MessageID,
			BotID:             d.BotID,
			ChatID:            d.ChatID,
			ChatName:          d.ChatName,
			Outcome:           orName(d.Outcome, TelegramOutcomeUnspecified),
			Failure:           orName(d.Failure, TelegramFailureUnspecified),
			Attempts:          d.Attempts,
			NextAttemptAt:     d.NextAttemptAt,
			TelegramMessageID: int64(d.TelegramMessageID),
			HTTPStatus:        d.HTTPStatus,
			ErrorMessage:      d.ErrorMessage,
			SentAt:            d.SentAt,
			CreatedAt:         d.CreatedAt,
			UpdatedAt:         d.UpdatedAt,
			Responses:         responsesFromWire(d.Responses),
		})
	}
	return out
}
