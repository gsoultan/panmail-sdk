package panmail_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	panmail "github.com/gsoultan/panmail-sdk"
)

func orderShipped() panmail.Telegram {
	return panmail.Telegram{
		BotID:          "3f1c2b7a-0000-4000-8000-0000000000f4",
		IdempotencyKey: "order-1042/shipped",
		Recipients:     []panmail.TelegramRecipient{{ChatID: "123456789", Name: "Ana"}},
		Text:           "Your order A-1042 has shipped.",
	}
}

func telegramQueued(messageID string) map[string]any {
	return map[string]any{
		"message": map[string]any{
			"id":             messageID,
			"botId":          "3f1c2b7a-0000-4000-8000-0000000000f4",
			"idempotencyKey": "order-1042/shipped",
			"content":        map[string]any{"type": "TELEGRAM_MEDIA_TYPE_TEXT", "text": "Your order A-1042 has shipped."},
			"recipients":     1,
			"createdAt":      "2026-12-01T10:00:02Z",
			"deliveries": []map[string]any{{
				"id":            "d1",
				"messageId":     messageID,
				"botId":         "3f1c2b7a-0000-4000-8000-0000000000f4",
				"chatId":        "123456789",
				"chatName":      "Ana",
				"outcome":       "TELEGRAM_OUTCOME_QUEUED",
				"nextAttemptAt": "2026-12-01T10:00:02Z",
				"createdAt":     "2026-12-01T10:00:02Z",
				"updatedAt":     "2026-12-01T10:00:02Z",
			}},
		},
	}
}

func TestSendTelegram(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, telegramQueued("m1")) })

	result, err := client(t, g).SendTelegram(context.Background(), orderShipped())
	if err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}

	if got := g.requests[0].URL.Path; got != "/panmail.v1.TelegramService/SendTelegram" {
		t.Errorf("path = %s", got)
	}
	want := map[string]any{
		"botId":          "3f1c2b7a-0000-4000-8000-0000000000f4",
		"idempotencyKey": "order-1042/shipped",
		"recipients":     []any{map[string]any{"chatId": "123456789", "name": "Ana"}},
		"content":        map[string]any{"type": "TELEGRAM_MEDIA_TYPE_TEXT", "text": "Your order A-1042 has shipped."},
	}
	if !reflect.DeepEqual(g.bodies[0], want) {
		t.Errorf("body = %v\nwant   %v", g.bodies[0], want)
	}

	at := time.Date(2026, 12, 1, 10, 0, 2, 0, time.UTC)
	wantResult := panmail.TelegramResult{Message: panmail.TelegramMessage{
		ID: "m1", BotID: "3f1c2b7a-0000-4000-8000-0000000000f4", IdempotencyKey: "order-1042/shipped",
		Type: panmail.TelegramText, Text: "Your order A-1042 has shipped.", ParseMode: panmail.TelegramPlain,
		Recipients: 1, CreatedAt: at,
		Deliveries: []panmail.TelegramDelivery{{
			ID: "d1", MessageID: "m1", BotID: "3f1c2b7a-0000-4000-8000-0000000000f4", ChatID: "123456789", ChatName: "Ana",
			Outcome: panmail.TelegramOutcomeQueued, Failure: panmail.TelegramFailureUnspecified,
			NextAttemptAt: at, CreatedAt: at, UpdatedAt: at,
		}},
	}}
	if !reflect.DeepEqual(result, wantResult) {
		t.Errorf("result = %+v\nwant     %+v", result, wantResult)
	}
}

func TestSendTelegramCarriesAFileAndButtons(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, telegramQueued("m1")) })
	send := orderShipped()
	send.Recipients = append(send.Recipients, panmail.TelegramRecipient{ChatID: "@acme_news"})
	send.Type = panmail.TelegramDocument
	send.MediaID = "media-1"
	send.Text = "<b>Invoice</b> A-1042"
	send.ParseMode = panmail.TelegramHTML
	send.Buttons = [][]panmail.TelegramButton{
		{{Text: "Track", URL: "https://acme.example/t/1042"}, {Text: "Help", CallbackData: "help:1042"}},
	}
	send.Silent, send.ProtectContent = true, true
	send.Name = "Invoices"
	send.Metadata = map[string]string{"order": "1042"}

	if _, err := client(t, g).SendTelegram(context.Background(), send); err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}

	body := g.bodies[0]
	wantContent := map[string]any{
		"type": "TELEGRAM_MEDIA_TYPE_DOCUMENT", "text": "<b>Invoice</b> A-1042", "parseMode": "TELEGRAM_PARSE_MODE_HTML",
		"mediaId": "media-1", "silent": true, "protectContent": true,
		"buttons": []any{map[string]any{"buttons": []any{
			map[string]any{"text": "Track", "url": "https://acme.example/t/1042"},
			map[string]any{"text": "Help", "callbackData": "help:1042"},
		}}},
	}
	if !reflect.DeepEqual(body["content"], wantContent) {
		t.Errorf("content = %v\nwant      %v", body["content"], wantContent)
	}
	if !reflect.DeepEqual(body["recipients"], []any{
		map[string]any{"chatId": "123456789", "name": "Ana"}, map[string]any{"chatId": "@acme_news"},
	}) {
		t.Errorf("recipients = %v", body["recipients"])
	}
	if body["name"] != "Invoices" || !reflect.DeepEqual(body["metadata"], map[string]any{"order": "1042"}) {
		t.Errorf("body = %v", body)
	}
}

func TestSendTelegramRefusesWhatTheGatewayWould(t *testing.T) {
	cases := map[string]func(*panmail.Telegram){
		"no key":             func(s *panmail.Telegram) { s.IdempotencyKey = "" },
		"a long key":         func(s *panmail.Telegram) { s.IdempotencyKey = strings.Repeat("k", 201) },
		"the gateway's key":  func(s *panmail.Telegram) { s.IdempotencyKey = "auto:1" },
		"no bot":             func(s *panmail.Telegram) { s.BotID = "" },
		"no chats":           func(s *panmail.Telegram) { s.Recipients = nil },
		"no chat id":         func(s *panmail.Telegram) { s.Recipients = []panmail.TelegramRecipient{{Name: "Ana"}} },
		"an unknown type":    func(s *panmail.Telegram) { s.Type = "STICKER" },
		"an unknown mode":    func(s *panmail.Telegram) { s.ParseMode = "MARKDOWN" },
		"no text":            func(s *panmail.Telegram) { s.Text = "" },
		"a text with a file": func(s *panmail.Telegram) { s.MediaURL = "https://acme.example/a.png" },
		"a file without one": func(s *panmail.Telegram) { s.Type = panmail.TelegramPhoto },
		"a file with both": func(s *panmail.Telegram) {
			s.Type, s.MediaID, s.MediaURL = panmail.TelegramPhoto, "m", "https://acme.example/a.png"
		},
		"a file without a preview": func(s *panmail.Telegram) {
			s.Type, s.MediaID, s.DisableLinkPreview = panmail.TelegramPhoto, "m", true
		},
		"an empty row": func(s *panmail.Telegram) { s.Buttons = [][]panmail.TelegramButton{{}} },
		"a button with both": func(s *panmail.Telegram) {
			s.Buttons = [][]panmail.TelegramButton{{{Text: "x", URL: "https://a", CallbackData: "x"}}}
		},
		"a button with none": func(s *panmail.Telegram) { s.Buttons = [][]panmail.TelegramButton{{{Text: "x"}}} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, telegramQueued("m1")) })
			send := orderShipped()
			change(&send)

			if _, err := client(t, g).SendTelegram(context.Background(), send); err == nil {
				t.Fatal("SendTelegram accepted it")
			}
			if g.calls != 0 {
				t.Errorf("the gateway was called %d times", g.calls)
			}
		})
	}

	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, telegramQueued("m1")) })
	send := orderShipped()
	send.IdempotencyKey = ""
	if _, err := client(t, g).SendTelegram(context.Background(), send); !errors.Is(err, panmail.ErrNoTelegramIdempotencyKey) {
		t.Errorf("error = %v, want ErrNoTelegramIdempotencyKey", err)
	}
}

func TestSendTelegramReportsADuplicate(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := telegramQueued("m_first")
		body["duplicate"] = true
		writeJSON(w, http.StatusOK, body)
	})

	result, err := client(t, g).SendTelegram(context.Background(), orderShipped())
	if err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}
	if !result.Duplicate || result.Message.ID != "m_first" {
		t.Errorf("result = %+v, want the first send marked duplicate", result)
	}
}

func TestSendTelegramRefusesAnAnswerWithoutTheMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })

	if _, err := client(t, g).SendTelegram(context.Background(), orderShipped()); err == nil {
		t.Fatal("SendTelegram accepted an answer without the send")
	}
}

func TestAReusedTelegramKeyIsItsOwnRefusal(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusConflict, "already_exists", "idempotency key reused for a different send")
	})

	_, err := client(t, g).SendTelegram(context.Background(), orderShipped())

	var conflict *panmail.IdempotencyKeyConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("error = %v (%T), want *IdempotencyKeyConflictError", err, err)
	}
}

// failed_precondition on a Telegram send is the bot or its media refusing —
// never a suppressed recipient.
func TestATelegramFailedPreconditionIsNotASuppression(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", "telegram: the bot's token cannot be read")
	})

	_, err := client(t, g).SendTelegram(context.Background(), orderShipped())

	var suppressed *panmail.SuppressedRecipientError
	if errors.As(err, &suppressed) {
		t.Fatal("a Telegram failed_precondition was read as a suppressed recipient")
	}
	var apiErr *panmail.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "failed_precondition" {
		t.Fatalf("error = %v (%T), want the APIError", err, err)
	}
}

func TestSendTelegramRetriesAnUnknownOutcomeOnlyWhenAsked(t *testing.T) {
	g := flakyGateway(t, func(w http.ResponseWriter, call int) {
		if call == 1 {
			drop()
		}
		body := telegramQueued("m_first")
		body["duplicate"] = true
		writeJSON(w, http.StatusOK, body)
	})

	result, err := g.client(t, panmail.WithTransportRetries(1)).SendTelegram(context.Background(), orderShipped())
	if err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}
	if result.Message.ID != "m_first" || g.calls() != 2 {
		t.Errorf("message %q after %d calls, want m_first after 2", result.Message.ID, g.calls())
	}
	for i, key := range g.sentKeys() {
		if key != "order-1042/shipped" {
			t.Errorf("attempt %d carried idempotencyKey %v", i+1, key)
		}
	}

	once := flakyGateway(t, func(http.ResponseWriter, int) { drop() })
	if _, err := once.client(t).SendTelegram(context.Background(), orderShipped()); err == nil {
		t.Fatal("SendTelegram succeeded against a gateway that hung up")
	}
	if once.calls() != 1 {
		t.Errorf("without WithTransportRetries the gateway was called %d times, want 1", once.calls())
	}
}

func TestSendTelegramDoesNotRetryARefusal(t *testing.T) {
	g := flakyGateway(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "invalid_argument", "a text message is at most 4096 characters")
	})

	if _, err := g.client(t, panmail.WithTransportRetries(3)).SendTelegram(context.Background(), orderShipped()); err == nil {
		t.Fatal("SendTelegram succeeded against a refusal")
	}
	if g.calls() != 1 {
		t.Errorf("the gateway was called %d times, want 1", g.calls())
	}
}

func TestTelegramMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := telegramQueued("m1")
		d := body["message"].(map[string]any)["deliveries"].([]map[string]any)[0]
		d["outcome"] = "TELEGRAM_OUTCOME_FAILED"
		d["failure"] = "TELEGRAM_FAILURE_BLOCKED"
		d["telegramMessageId"] = "9007199254740993"
		d["httpStatus"] = 403
		d["errorMessage"] = "Forbidden: bot was blocked by the user"
		writeJSON(w, http.StatusOK, body)
	})

	m, err := client(t, g).TelegramMessage(context.Background(), "m1")
	if err != nil {
		t.Fatalf("TelegramMessage: %v", err)
	}
	if got := g.requests[0].URL.Path; got != "/panmail.v1.TelegramService/GetTelegramMessage" {
		t.Errorf("path = %s", got)
	}
	if g.bodies[0]["id"] != "m1" {
		t.Errorf("body = %v", g.bodies[0])
	}
	d := m.Deliveries[0]
	// The id is past 2^53: read as a float64 it would come back one off.
	if d.Outcome != panmail.TelegramOutcomeFailed || d.Failure != panmail.TelegramFailureBlocked ||
		d.TelegramMessageID != 9007199254740993 || d.HTTPStatus != 403 {
		t.Errorf("delivery = %+v", d)
	}
}

func TestTelegramMessageNeedsAnID(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, telegramQueued("m1")) })

	if _, err := client(t, g).TelegramMessage(context.Background(), ""); !errors.Is(err, panmail.ErrNoTelegramMessageID) {
		t.Errorf("error = %v, want ErrNoTelegramMessageID", err)
	}
	if g.calls != 0 {
		t.Errorf("the gateway was called %d times", g.calls)
	}
}

func TestUploadTelegramMedia(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"mediaId": "media-1", "size": "5"})
	})

	media, err := client(t, g).UploadTelegramMedia(context.Background(), "bot-1", "a.pdf", "", []byte("hello"))
	if err != nil {
		t.Fatalf("UploadTelegramMedia: %v", err)
	}
	if got := g.requests[0].URL.Path; got != "/panmail.v1.TelegramService/UploadTelegramMedia" {
		t.Errorf("path = %s", got)
	}
	want := map[string]any{"botId": "bot-1", "fileName": "a.pdf", "content": base64.StdEncoding.EncodeToString([]byte("hello"))}
	if !reflect.DeepEqual(g.bodies[0], want) {
		t.Errorf("body = %v\nwant   %v", g.bodies[0], want)
	}
	if media != (panmail.TelegramMedia{ID: "media-1", Size: 5}) {
		t.Errorf("media = %+v", media)
	}
}

func TestUploadTelegramMediaRefusesWhatTheGatewayWould(t *testing.T) {
	cases := map[string]func() (string, string, []byte){
		"no bot":      func() (string, string, []byte) { return "", "a.pdf", []byte("x") },
		"no name":     func() (string, string, []byte) { return "b", "", []byte("x") },
		"no content":  func() (string, string, []byte) { return "b", "a.pdf", nil },
		"a large one": func() (string, string, []byte) { return "b", "a.pdf", make([]byte, panmail.MaxTelegramUpload+1) },
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{"mediaId": "m"}) })
			bot, file, content := args()
			if _, err := client(t, g).UploadTelegramMedia(context.Background(), bot, file, "", content); err == nil {
				t.Fatal("UploadTelegramMedia accepted it")
			}
			if g.calls != 0 {
				t.Errorf("the gateway was called %d times", g.calls)
			}
		})
	}
}

// An upload whose answer was lost is not asked again: a repeat would store
// the file twice.
func TestUploadTelegramMediaIsNotRetried(t *testing.T) {
	g := flakyGateway(t, func(http.ResponseWriter, int) { drop() })
	if _, err := g.client(t, panmail.WithTransportRetries(3)).UploadTelegramMedia(context.Background(), "b", "a.pdf", "", []byte("x")); err == nil {
		t.Fatal("UploadTelegramMedia succeeded against a gateway that hung up")
	}
	if g.calls() != 1 {
		t.Errorf("the gateway was called %d times, want 1", g.calls())
	}
}

func TestParseWebhookReadsASentTelegram(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "telegram_sent")).Payload.(*panmail.TelegramEvent)
	want := &panmail.TelegramEvent{
		MessageID: "0193b2f1-0000-7000-8000-0000000000d1", DeliveryID: "0193b2f1-0000-7000-8000-0000000000d2",
		BotID: "3f1c2b7a-0000-4000-8000-0000000000f4", ChatID: "123456789", ChatName: "Ana", Type: "photo",
		Outcome: panmail.TelegramOutcomeSent, Failure: panmail.TelegramFailureUnspecified, TelegramMessageID: 4211,
		Attempts: 1, Metadata: map[string]string{"order": "1042"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %+v\nwant      %+v", got, want)
	}
}

func TestParseWebhookReadsAFailedTelegram(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "telegram_failed")).Payload.(*panmail.TelegramEvent)
	if got.Outcome != panmail.TelegramOutcomeFailed || got.Failure != panmail.TelegramFailureBlocked ||
		got.ChatID != "5550001111" || !strings.Contains(got.ErrorMessage, "blocked") {
		t.Errorf("payload = %+v", got)
	}
}

func TestParseWebhookReadsATelegramMessageReceived(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "telegram_message_received")).Payload.(*panmail.TelegramInbound)
	want := &panmail.TelegramInbound{
		BotID: "3f1c2b7a-0000-4000-8000-0000000000f4", ConversationID: "0193b2f1-0000-7000-8000-0000000000e1",
		MessageID: "0193b2f1-0000-7000-8000-0000000000e2", ChatID: "123456789", ChatType: "private", ChatTitle: "Ana Wijaya",
		FromID: 123456789, FromName: "Ana Wijaya", FromUsername: "anawijaya", Type: "document", Text: "The signed form",
		TelegramMessageID: 706, ReplyToMessageID: 4211, HasFile: true, FileName: "form.pdf", MimeType: "application/pdf",
		ReceivedAt: time.Unix(1764583200, 0).UTC(),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %+v\nwant      %+v", got, want)
	}
}

func TestParseWebhookReadsATelegramButtonPress(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "telegram_callback")).Payload.(*panmail.TelegramInbound)
	if got.Type != "callback" || got.CallbackData != "track:A-1042" || got.TelegramMessageID != 4211 || got.Text != "" {
		t.Errorf("payload = %+v", got)
	}
}

func TestParseWebhookReadsATelegramChatStatus(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "telegram_chat_status")).Payload.(*panmail.TelegramChatStatus)
	want := &panmail.TelegramChatStatus{
		BotID: "3f1c2b7a-0000-4000-8000-0000000000f4", ConversationID: "0193b2f1-0000-7000-8000-0000000000e4",
		ChatID: "5550001111", ChatType: "private", ChatTitle: "Budi", OldStatus: "member", NewStatus: "kicked",
		Blocked: true, ByID: 5550001111, ByName: "Budi", ChangedAt: time.Unix(1764583100, 0).UTC(),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %+v\nwant      %+v", got, want)
	}
}

func TestParseWebhookReadsATelegramBotGoingUnhealthy(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "telegram_bot_unhealthy")).Payload.(*panmail.PushProviderHealth)
	if got.Channel != "TELEGRAM" || got.Health != "UNHEALTHY" || got.ProviderName != "Order updates" {
		t.Errorf("payload = %+v", got)
	}
}

func TestTelegramConstantsMatchTheSharedFixtures(t *testing.T) {
	checkFixture(t, "telegram-outcomes.json", map[string]string{
		"UNSPECIFIED": string(panmail.TelegramOutcomeUnspecified),
		"QUEUED":      string(panmail.TelegramOutcomeQueued),
		"SENT":        string(panmail.TelegramOutcomeSent),
		"RETRYING":    string(panmail.TelegramOutcomeRetrying),
		"FAILED":      string(panmail.TelegramOutcomeFailed),
	})
	checkFixture(t, "telegram-failures.json", map[string]string{
		"UNSPECIFIED":    string(panmail.TelegramFailureUnspecified),
		"BLOCKED":        string(panmail.TelegramFailureBlocked),
		"CHAT_NOT_FOUND": string(panmail.TelegramFailureChatNotFound),
		"NOT_A_MEMBER":   string(panmail.TelegramFailureNotAMember),
		"DEACTIVATED":    string(panmail.TelegramFailureDeactivated),
		"BAD_REQUEST":    string(panmail.TelegramFailureBadRequest),
		"UNAUTHORIZED":   string(panmail.TelegramFailureUnauthorized),
		"UNKNOWN":        string(panmail.TelegramFailureUnknown),
		"GAVE_UP":        string(panmail.TelegramFailureGaveUp),
	})
}

func TestSendTelegramStopsRetryingAtTheDeadline(t *testing.T) {
	g := flakyGateway(t, func(http.ResponseWriter, int) { drop() })

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	_, err := g.client(t, panmail.WithTransportRetries(100)).SendTelegram(ctx, orderShipped())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want it to say the deadline ended it", err)
	}
}

func TestSendTelegramRefusesTooManyChats(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, telegramQueued("m1")) })
	send := orderShipped()
	send.Recipients = make([]panmail.TelegramRecipient, 10_001)
	for i := range send.Recipients {
		send.Recipients[i] = panmail.TelegramRecipient{ChatID: "1"}
	}

	if _, err := client(t, g).SendTelegram(context.Background(), send); err == nil {
		t.Fatal("SendTelegram accepted 10,001 chats")
	}
	if g.calls != 0 {
		t.Errorf("the gateway was called %d times", g.calls)
	}
}

func TestTelegramMessageReportsWhatWentWrong(t *testing.T) {
	refused := respond(t, func(w http.ResponseWriter, _ int) { refuse(w, http.StatusNotFound, "not_found", "no such send") })
	if _, err := client(t, refused).TelegramMessage(context.Background(), "m1"); err == nil {
		t.Error("TelegramMessage took a refusal for an answer")
	}

	empty := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })
	if _, err := client(t, empty).TelegramMessage(context.Background(), "m1"); err == nil {
		t.Error("TelegramMessage took an answer without the send")
	}
}

func TestUploadTelegramMediaReportsWhatWentWrong(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, _ int){
		"a refusal": func(w http.ResponseWriter, _ int) {
			refuse(w, http.StatusBadRequest, "invalid_argument", "the file is too large")
		},
		"no id": func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{"size": "5"}) },
		"a size of words": func(w http.ResponseWriter, _ int) {
			writeJSON(w, http.StatusOK, map[string]any{"mediaId": "m", "size": "five"})
		},
		"a size of a bool": func(w http.ResponseWriter, _ int) {
			writeJSON(w, http.StatusOK, map[string]any{"mediaId": "m", "size": true})
		},
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			g := respond(t, handler)
			if _, err := client(t, g).UploadTelegramMedia(context.Background(), "b", "a.pdf", "", []byte("x")); err == nil {
				t.Fatal("UploadTelegramMedia took it for an answer")
			}
		})
	}
}

// The gateway sends a size as a string, as protobuf JSON does for int64, but
// a number is read too.
func TestUploadTelegramMediaReadsANumericSize(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"mediaId": "m", "size": 7})
	})
	media, err := client(t, g).UploadTelegramMedia(context.Background(), "b", "a.pdf", "", []byte("x"))
	if err != nil {
		t.Fatalf("UploadTelegramMedia: %v", err)
	}
	if media.Size != 7 {
		t.Errorf("size = %d, want 7", media.Size)
	}
}

func TestParseWebhookRefusesATelegramPayloadItDoesNotKnow(t *testing.T) {
	for _, event := range []panmail.TriggerEvent{
		panmail.TriggerEventTelegramSent,
		panmail.TriggerEventTelegramMessageReceived,
		panmail.TriggerEventTelegramChatStatus,
	} {
		t.Run(string(event), func(t *testing.T) {
			if _, err := parse(t, envelopeWith(t, event, map[string]any{"chat_id": 5})); err == nil {
				t.Error("ParseWebhook read a chat id that is a number, not text")
			}
		})
	}
}
