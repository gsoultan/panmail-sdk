package panmail_test

import (
	"context"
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
		BotID:          "0193b2f1-0000-7000-8000-0000000000b1",
		IdempotencyKey: "order-1042/shipped",
		Recipients:     []panmail.TelegramRecipient{{ChatID: "123456789", Name: "Ana"}},
		Content:        panmail.TelegramContent{Text: "Order 1042 has shipped."},
	}
}

func telegramQueued(messageID string) map[string]any {
	return map[string]any{
		"message": map[string]any{
			"id":             messageID,
			"botId":          "0193b2f1-0000-7000-8000-0000000000b1",
			"idempotencyKey": "order-1042/shipped",
			"content":        map[string]any{"type": "TELEGRAM_MEDIA_TYPE_TEXT", "text": "Order 1042 has shipped."},
			"recipients":     1,
			"createdAt":      "2026-12-01T10:00:02Z",
			"deliveries": []map[string]any{{
				"id":            "d1",
				"messageId":     messageID,
				"botId":         "0193b2f1-0000-7000-8000-0000000000b1",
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
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, telegramQueued("m1"))
	})

	result, err := client(t, g).SendTelegram(context.Background(), orderShipped())
	if err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}

	if got := g.requests[0].URL.Path; got != "/panmail.v1.TelegramService/SendTelegram" {
		t.Errorf("path = %s", got)
	}
	body := g.bodies[0]
	if body["idempotencyKey"] != "order-1042/shipped" || body["botId"] != "0193b2f1-0000-7000-8000-0000000000b1" {
		t.Errorf("body = %v", body)
	}
	if !reflect.DeepEqual(body["recipients"], []any{map[string]any{"chatId": "123456789", "name": "Ana"}}) {
		t.Errorf("recipients = %v", body["recipients"])
	}
	// An empty type is sent as TEXT, and plain text carries no parse mode:
	// protobuf JSON leaves the zero value out.
	if !reflect.DeepEqual(body["content"], map[string]any{"type": "TELEGRAM_MEDIA_TYPE_TEXT", "text": "Order 1042 has shipped."}) {
		t.Errorf("content = %v", body["content"])
	}

	at := time.Date(2026, 12, 1, 10, 0, 2, 0, time.UTC)
	want := panmail.TelegramResult{Message: panmail.TelegramMessage{
		ID: "m1", BotID: "0193b2f1-0000-7000-8000-0000000000b1", IdempotencyKey: "order-1042/shipped",
		Content: panmail.TelegramContent{
			Type: panmail.TelegramMediaText, Text: "Order 1042 has shipped.", ParseMode: panmail.TelegramParsePlain,
		},
		Recipients: 1, CreatedAt: at,
		Deliveries: []panmail.TelegramDelivery{{
			ID: "d1", MessageID: "m1", BotID: "0193b2f1-0000-7000-8000-0000000000b1", ChatID: "123456789",
			ChatName: "Ana", Outcome: panmail.TelegramOutcomeQueued, Failure: panmail.TelegramFailureUnspecified,
			NextAttemptAt: at, CreatedAt: at, UpdatedAt: at,
		}},
	}}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("result = %+v\nwant     %+v", result, want)
	}
}

func TestSendTelegramCarriesAFileAndButtons(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, telegramQueued("m1")) })
	send := orderShipped()
	send.Name = "Shipping notices"
	send.Metadata = map[string]string{"order": "1042"}
	send.Content = panmail.TelegramContent{
		Type: panmail.TelegramMediaPhoto, Text: "<b>Shipped</b>", ParseMode: panmail.TelegramParseHTML,
		MediaURL: "https://cdn.example.com/parcel.jpg", Silent: true, ProtectContent: true,
		Buttons: [][]panmail.TelegramButton{{
			{Text: "Track", URL: "https://example.com/t/1042"},
			{Text: "Got it", CallbackData: "ack:1042"},
		}},
	}

	if _, err := client(t, g).SendTelegram(context.Background(), send); err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}

	body := g.bodies[0]
	if body["name"] != "Shipping notices" || !reflect.DeepEqual(body["metadata"], map[string]any{"order": "1042"}) {
		t.Errorf("body = %v", body)
	}
	want := map[string]any{
		"type": "TELEGRAM_MEDIA_TYPE_PHOTO", "text": "<b>Shipped</b>", "parseMode": "TELEGRAM_PARSE_MODE_HTML",
		"mediaUrl": "https://cdn.example.com/parcel.jpg", "silent": true, "protectContent": true,
		"buttons": []any{map[string]any{"buttons": []any{
			map[string]any{"text": "Track", "url": "https://example.com/t/1042"},
			map[string]any{"text": "Got it", "callbackData": "ack:1042"},
		}}},
	}
	if !reflect.DeepEqual(body["content"], want) {
		t.Errorf("content = %v\nwant      %v", body["content"], want)
	}
}

func TestSendTelegramRefusesWhatTheGatewayWould(t *testing.T) {
	cases := map[string]func(*panmail.Telegram){
		"no key":            func(m *panmail.Telegram) { m.IdempotencyKey = "" },
		"a long key":        func(m *panmail.Telegram) { m.IdempotencyKey = strings.Repeat("k", 201) },
		"a reserved key":    func(m *panmail.Telegram) { m.IdempotencyKey = "auto:1" },
		"no bot":            func(m *panmail.Telegram) { m.BotID = "" },
		"no recipients":     func(m *panmail.Telegram) { m.Recipients = nil },
		"no chat":           func(m *panmail.Telegram) { m.Recipients = []panmail.TelegramRecipient{{Name: "Ana"}} },
		"no text":           func(m *panmail.Telegram) { m.Content.Text = " " },
		"an unknown type":   func(m *panmail.Telegram) { m.Content.Type = "PHOTO" },
		"an unknown parse":  func(m *panmail.Telegram) { m.Content.ParseMode = "HTML" },
		"a file without it": func(m *panmail.Telegram) { m.Content.Type = panmail.TelegramMediaDocument },
		"a file twice": func(m *panmail.Telegram) {
			m.Content = panmail.TelegramContent{Type: panmail.TelegramMediaDocument, MediaURL: "https://x.example/a.pdf", MediaID: "f1"}
		},
		"a button with both": func(m *panmail.Telegram) {
			m.Content.Buttons = [][]panmail.TelegramButton{{{Text: "x", URL: "https://x.example", CallbackData: "x"}}}
		},
		"a button with neither": func(m *panmail.Telegram) {
			m.Content.Buttons = [][]panmail.TelegramButton{{{Text: "x"}}}
		},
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

// failed_precondition on a Telegram send is the bot or the chat refusing —
// a blocked chat, a bot whose token Telegram refused — never a suppressed
// recipient.
func TestATelegramFailedPreconditionIsNotASuppression(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", "telegram: the chat blocked the bot")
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
		m := body["message"].(map[string]any)
		d := m["deliveries"].([]map[string]any)[0]
		d["outcome"] = "TELEGRAM_OUTCOME_SENT"
		// protobuf JSON writes an int64 as a string.
		d["telegramMessageId"] = "9007199254740993"
		d["sentAt"] = "2026-12-01T10:00:03Z"
		d["attempts"] = 1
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
	if d.Outcome != panmail.TelegramOutcomeSent || d.TelegramMessageID != 9007199254740993 || d.Attempts != 1 ||
		!d.SentAt.Equal(time.Date(2026, 12, 1, 10, 0, 3, 0, time.UTC)) {
		t.Errorf("delivery = %+v", d)
	}
}

func TestTelegramMessageReadsAFailure(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := telegramQueued("m1")
		d := body["message"].(map[string]any)["deliveries"].([]map[string]any)[0]
		d["outcome"] = "TELEGRAM_OUTCOME_FAILED"
		d["failure"] = "TELEGRAM_FAILURE_BLOCKED"
		d["httpStatus"] = 403
		d["errorMessage"] = "Forbidden: bot was blocked by the user"
		writeJSON(w, http.StatusOK, body)
	})

	m, err := client(t, g).TelegramMessage(context.Background(), "m1")
	if err != nil {
		t.Fatalf("TelegramMessage: %v", err)
	}
	d := m.Deliveries[0]
	if d.Outcome != panmail.TelegramOutcomeFailed || d.Failure != panmail.TelegramFailureBlocked ||
		d.HTTPStatus != 403 || d.TelegramMessageID != 0 {
		t.Errorf("delivery = %+v", d)
	}
}

// A message id that is not a number fails the read instead of reading as
// zero, which would look like a message Telegram never took.
func TestTelegramMessageRefusesAMessageIDThatIsNotANumber(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := telegramQueued("m1")
		body["message"].(map[string]any)["deliveries"].([]map[string]any)[0]["telegramMessageId"] = "12x"
		writeJSON(w, http.StatusOK, body)
	})

	if _, err := client(t, g).TelegramMessage(context.Background(), "m1"); err == nil {
		t.Fatal("TelegramMessage accepted a message id that is not a number")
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
