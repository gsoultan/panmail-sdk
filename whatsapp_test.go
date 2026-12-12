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

func invoiceReady() panmail.WhatsApp {
	return panmail.WhatsApp{
		ProviderID:     "3f1c2b7a-0000-4000-8000-0000000000f2",
		TemplateID:     "0193b2f1-0000-7000-8000-0000000000c6",
		IdempotencyKey: "invoice-1042/ready",
		Recipients: []panmail.WhatsAppRecipient{
			{Number: "6281234567890", Name: "Ana", Values: []string{"Ana", "INV-1042"}},
		},
	}
}

func whatsAppQueued(messageID string) map[string]any {
	return map[string]any{
		"message": map[string]any{
			"id":             messageID,
			"providerId":     "3f1c2b7a-0000-4000-8000-0000000000f2",
			"idempotencyKey": "invoice-1042/ready",
			"mode":           "WHATS_APP_SEND_MODE_DIRECT",
			"templateId":     "0193b2f1-0000-7000-8000-0000000000c6",
			"templateName":   "invoice_ready",
			"language":       "id",
			"recipients":     1,
			"createdAt":      "2026-12-01T10:00:02Z",
			"deliveries": []map[string]any{{
				"id":            "d1",
				"messageId":     messageID,
				"providerId":    "3f1c2b7a-0000-4000-8000-0000000000f2",
				"toNumber":      "6281234567890",
				"toName":        "Ana",
				"outcome":       "WHATS_APP_OUTCOME_QUEUED",
				"nextAttemptAt": "2026-12-01T10:00:02Z",
				"createdAt":     "2026-12-01T10:00:02Z",
				"updatedAt":     "2026-12-01T10:00:02Z",
			}},
		},
	}
}

func TestSendWhatsApp(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, whatsAppQueued("m1"))
	})

	result, err := client(t, g).SendWhatsApp(context.Background(), invoiceReady())
	if err != nil {
		t.Fatalf("SendWhatsApp: %v", err)
	}

	if got := g.requests[0].URL.Path; got != "/panmail.v1.WhatsAppService/SendWhatsApp" {
		t.Errorf("path = %s", got)
	}
	body := g.bodies[0]
	if body["idempotencyKey"] != "invoice-1042/ready" || body["mode"] != "WHATS_APP_SEND_MODE_DIRECT" ||
		body["templateId"] != "0193b2f1-0000-7000-8000-0000000000c6" {
		t.Errorf("body = %v", body)
	}
	recipients, _ := body["recipients"].([]any)
	want := map[string]any{"number": "6281234567890", "name": "Ana", "values": []any{"Ana", "INV-1042"}}
	if len(recipients) != 1 || !reflect.DeepEqual(recipients[0], want) {
		t.Errorf("recipients = %v", body["recipients"])
	}
	if _, ok := body["sendAt"]; ok {
		t.Errorf("a send now carried sendAt %v", body["sendAt"])
	}

	at := time.Date(2026, 12, 1, 10, 0, 2, 0, time.UTC)
	wantResult := panmail.WhatsAppResult{Message: panmail.WhatsAppMessage{
		ID: "m1", ProviderID: "3f1c2b7a-0000-4000-8000-0000000000f2", IdempotencyKey: "invoice-1042/ready",
		Mode: panmail.WhatsAppModeDirect, TemplateID: "0193b2f1-0000-7000-8000-0000000000c6", TemplateName: "invoice_ready",
		Language: "id", Recipients: 1, BulkState: "WHATS_APP_BULK_STATE_UNSPECIFIED", CreatedAt: at,
		Deliveries: []panmail.WhatsAppDelivery{{
			ID: "d1", MessageID: "m1", ProviderID: "3f1c2b7a-0000-4000-8000-0000000000f2", ToNumber: "6281234567890",
			ToName: "Ana", Outcome: panmail.WhatsAppOutcomeQueued, Status: panmail.WhatsAppStatusUnspecified,
			NextAttemptAt: at, CreatedAt: at, UpdatedAt: at,
		}},
	}}
	if !reflect.DeepEqual(result, wantResult) {
		t.Errorf("result = %+v\nwant     %+v", result, wantResult)
	}
}

func TestSendWhatsAppCarriesABulkSend(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, whatsAppQueued("m1")) })
	send := invoiceReady()
	send.Mode = panmail.WhatsAppModeBulk
	send.Name = "December invoices"
	send.SendAt = time.Date(2026, 12, 2, 1, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	send.HeaderFormat = "DOCUMENT"
	send.HeaderParams = []panmail.WhatsAppHeaderParam{{Key: "url", Value: "https://cdn.example.com/i.pdf"}}
	send.Buttons = []panmail.WhatsAppButtonParam{{Index: "0", Type: "url", Value: "1042"}}
	send.Metadata = map[string]string{"batch": "dec"}

	if _, err := client(t, g).SendWhatsApp(context.Background(), send); err != nil {
		t.Fatalf("SendWhatsApp: %v", err)
	}

	body := g.bodies[0]
	for field, want := range map[string]any{
		"mode": "WHATS_APP_SEND_MODE_BULK", "name": "December invoices", "sendAt": "2026-12-01T18:00:00Z",
		"headerFormat": "DOCUMENT",
	} {
		if body[field] != want {
			t.Errorf("%s = %v, want %v", field, body[field], want)
		}
	}
	if !reflect.DeepEqual(body["headerParams"], []any{map[string]any{"key": "url", "value": "https://cdn.example.com/i.pdf"}}) {
		t.Errorf("headerParams = %v", body["headerParams"])
	}
	if !reflect.DeepEqual(body["buttons"], []any{map[string]any{"index": "0", "type": "url", "value": "1042"}}) {
		t.Errorf("buttons = %v", body["buttons"])
	}
	if !reflect.DeepEqual(body["metadata"], map[string]any{"batch": "dec"}) {
		t.Errorf("metadata = %v", body["metadata"])
	}
}

func TestSendWhatsAppRefusesWhatTheGatewayWould(t *testing.T) {
	cases := map[string]func(*panmail.WhatsApp){
		"no key":             func(w *panmail.WhatsApp) { w.IdempotencyKey = "" },
		"a long key":         func(w *panmail.WhatsApp) { w.IdempotencyKey = strings.Repeat("k", 201) },
		"no provider":        func(w *panmail.WhatsApp) { w.ProviderID = "" },
		"no template":        func(w *panmail.WhatsApp) { w.TemplateID = "" },
		"no recipients":      func(w *panmail.WhatsApp) { w.Recipients = nil },
		"no number":          func(w *panmail.WhatsApp) { w.Recipients = []panmail.WhatsAppRecipient{{Name: "Ana"}} },
		"an unknown mode":    func(w *panmail.WhatsApp) { w.Mode = "BULK" },
		"a scheduled direct": func(w *panmail.WhatsApp) { w.SendAt = time.Now().Add(time.Hour) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, whatsAppQueued("m1")) })
			send := invoiceReady()
			change(&send)

			if _, err := client(t, g).SendWhatsApp(context.Background(), send); err == nil {
				t.Fatal("SendWhatsApp accepted it")
			}
			if g.calls != 0 {
				t.Errorf("the gateway was called %d times", g.calls)
			}
		})
	}

	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, whatsAppQueued("m1")) })
	send := invoiceReady()
	send.IdempotencyKey = ""
	if _, err := client(t, g).SendWhatsApp(context.Background(), send); !errors.Is(err, panmail.ErrNoWhatsAppIdempotencyKey) {
		t.Errorf("error = %v, want ErrNoWhatsAppIdempotencyKey", err)
	}
}

func TestSendWhatsAppReportsADuplicate(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := whatsAppQueued("m_first")
		body["duplicate"] = true
		writeJSON(w, http.StatusOK, body)
	})

	result, err := client(t, g).SendWhatsApp(context.Background(), invoiceReady())
	if err != nil {
		t.Fatalf("SendWhatsApp: %v", err)
	}
	if !result.Duplicate || result.Message.ID != "m_first" {
		t.Errorf("result = %+v, want the first send marked duplicate", result)
	}
}

func TestSendWhatsAppRefusesAnAnswerWithoutTheMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })

	if _, err := client(t, g).SendWhatsApp(context.Background(), invoiceReady()); err == nil {
		t.Fatal("SendWhatsApp accepted an answer without the send")
	}
}

func TestAReusedWhatsAppKeyIsItsOwnRefusal(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusConflict, "already_exists", "idempotency key reused for a different send")
	})

	_, err := client(t, g).SendWhatsApp(context.Background(), invoiceReady())

	var conflict *panmail.IdempotencyKeyConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("error = %v (%T), want *IdempotencyKeyConflictError", err, err)
	}
}

// failed_precondition on a WhatsApp send is Qontak, or the provider's
// credentials, refusing — never a suppressed recipient.
func TestAWhatsAppFailedPreconditionIsNotASuppression(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", "qontak: 422 template is not approved")
	})

	_, err := client(t, g).SendWhatsApp(context.Background(), invoiceReady())

	var suppressed *panmail.SuppressedRecipientError
	if errors.As(err, &suppressed) {
		t.Fatal("a WhatsApp failed_precondition was read as a suppressed recipient")
	}
	var apiErr *panmail.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "failed_precondition" {
		t.Fatalf("error = %v (%T), want the APIError", err, err)
	}
}

func TestSendWhatsAppRetriesAnUnknownOutcomeOnlyWhenAsked(t *testing.T) {
	g := flakyGateway(t, func(w http.ResponseWriter, call int) {
		if call == 1 {
			drop()
		}
		body := whatsAppQueued("m_first")
		body["duplicate"] = true
		writeJSON(w, http.StatusOK, body)
	})

	result, err := g.client(t, panmail.WithTransportRetries(1)).SendWhatsApp(context.Background(), invoiceReady())
	if err != nil {
		t.Fatalf("SendWhatsApp: %v", err)
	}
	if result.Message.ID != "m_first" || g.calls() != 2 {
		t.Errorf("message %q after %d calls, want m_first after 2", result.Message.ID, g.calls())
	}
	for i, key := range g.sentKeys() {
		if key != "invoice-1042/ready" {
			t.Errorf("attempt %d carried idempotencyKey %v", i+1, key)
		}
	}

	once := flakyGateway(t, func(http.ResponseWriter, int) { drop() })
	if _, err := once.client(t).SendWhatsApp(context.Background(), invoiceReady()); err == nil {
		t.Fatal("SendWhatsApp succeeded against a gateway that hung up")
	}
	if once.calls() != 1 {
		t.Errorf("without WithTransportRetries the gateway was called %d times, want 1", once.calls())
	}
}

func TestSendWhatsAppDoesNotRetryARefusal(t *testing.T) {
	g := flakyGateway(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "invalid_argument", "template invoice_ready takes 2 values")
	})

	if _, err := g.client(t, panmail.WithTransportRetries(3)).SendWhatsApp(context.Background(), invoiceReady()); err == nil {
		t.Fatal("SendWhatsApp succeeded against a refusal")
	}
	if g.calls() != 1 {
		t.Errorf("the gateway was called %d times, want 1", g.calls())
	}
}

func TestWhatsAppMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := whatsAppQueued("m1")
		m := body["message"].(map[string]any)
		m["mode"] = "WHATS_APP_SEND_MODE_BULK"
		m["bulkState"] = "WHATS_APP_BULK_STATE_SENT"
		m["broadcastId"] = "b1"
		d := m["deliveries"].([]map[string]any)[0]
		d["outcome"] = "WHATS_APP_OUTCOME_ACCEPTED"
		d["status"] = "WHATS_APP_STATUS_READ"
		d["whatsappMessageId"] = "wamid.1"
		writeJSON(w, http.StatusOK, body)
	})

	m, err := client(t, g).WhatsAppMessage(context.Background(), "m1")
	if err != nil {
		t.Fatalf("WhatsAppMessage: %v", err)
	}
	if got := g.requests[0].URL.Path; got != "/panmail.v1.WhatsAppService/GetWhatsAppMessage" {
		t.Errorf("path = %s", got)
	}
	if g.bodies[0]["id"] != "m1" {
		t.Errorf("body = %v", g.bodies[0])
	}
	if m.Mode != panmail.WhatsAppModeBulk || m.BulkState != "WHATS_APP_BULK_STATE_SENT" || m.BroadcastID != "b1" {
		t.Errorf("message = %+v", m)
	}
	d := m.Deliveries[0]
	if d.Outcome != panmail.WhatsAppOutcomeAccepted || d.Status != panmail.WhatsAppStatusRead || d.WhatsAppMessageID != "wamid.1" {
		t.Errorf("delivery = %+v", d)
	}
}

func TestWhatsAppMessageNeedsAnID(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, whatsAppQueued("m1")) })

	if _, err := client(t, g).WhatsAppMessage(context.Background(), ""); !errors.Is(err, panmail.ErrNoWhatsAppMessageID) {
		t.Errorf("error = %v, want ErrNoWhatsAppMessageID", err)
	}
	if g.calls != 0 {
		t.Errorf("the gateway was called %d times", g.calls)
	}
}

func TestParseWebhookReadsAWhatsAppStatus(t *testing.T) {
	event := mustParse(t, gatewayBody(t, "whatsapp_status")).Payload.(*panmail.WhatsAppEvent)
	want := &panmail.WhatsAppEvent{
		MessageID: "0193b2f1-0000-7000-8000-0000000000c1", DeliveryID: "0193b2f1-0000-7000-8000-0000000000c2",
		ProviderID: "3f1c2b7a-0000-4000-8000-0000000000f2", Mode: panmail.WhatsAppModeDirect, TemplateName: "invoice_ready",
		ToNumber: "6281234567890", ToName: "Ana", Outcome: panmail.WhatsAppOutcomeAccepted, Status: panmail.WhatsAppStatusRead,
		BroadcastID: "b6f4c1d2-0000-4000-8000-000000000001", WhatsAppMessageID: "wamid.HBgNNjI4MTIzNDU2Nzg5MBUCABEYEjA=",
		Attempts: 1,
	}
	if !reflect.DeepEqual(event, want) {
		t.Errorf("payload = %+v\nwant      %+v", event, want)
	}
}

func TestParseWebhookReadsAnAcceptedWhatsAppSend(t *testing.T) {
	event := mustParse(t, gatewayBody(t, "whatsapp_accepted")).Payload.(*panmail.WhatsAppEvent)
	if event.Outcome != panmail.WhatsAppOutcomeAccepted || event.Status != panmail.WhatsAppStatusUnspecified ||
		!reflect.DeepEqual(event.Metadata, map[string]string{"order": "1042"}) {
		t.Errorf("payload = %+v", event)
	}
}

func TestParseWebhookReadsAFailedBulkWhatsAppSend(t *testing.T) {
	event := mustParse(t, gatewayBody(t, "whatsapp_bulk_failed")).Payload.(*panmail.WhatsAppEvent)
	if event.Mode != panmail.WhatsAppModeBulk || event.Recipients != 1200 || event.ToNumber != "" ||
		event.Outcome != panmail.WhatsAppOutcomeFailed || !strings.Contains(event.ErrorMessage, "row 12") {
		t.Errorf("payload = %+v", event)
	}
}

func TestParseWebhookReadsAWhatsAppMessageReceived(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "whatsapp_message_received")).Payload.(*panmail.WhatsAppInbound)
	want := &panmail.WhatsAppInbound{
		ProviderID: "3f1c2b7a-0000-4000-8000-0000000000f2", ConversationID: "0193b2f1-0000-7000-8000-0000000000c4",
		MessageID: "0193b2f1-0000-7000-8000-0000000000c5", RoomID: "d1a2b3c4-0000-4000-8000-000000000002",
		From: "6281234567890", Name: "Ana", Type: "text", Text: "Is my order on its way?",
		ReplyBefore: time.Unix(1764669602, 0).UTC(), ReceivedAt: time.Unix(1764583202, 0).UTC(),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %+v\nwant      %+v", got, want)
	}
}

func TestParseWebhookReadsAWhatsAppTemplateStatus(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "whatsapp_template_status")).Payload.(*panmail.WhatsAppTemplateStatus)
	want := &panmail.WhatsAppTemplateStatus{
		ProviderID: "3f1c2b7a-0000-4000-8000-0000000000f2", TemplateID: "0193b2f1-0000-7000-8000-0000000000c6",
		Name: "invoice_ready", Language: "id", Category: "UTILITY", Status: "APPROVED",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %+v\nwant      %+v", got, want)
	}
}

func TestParseWebhookReadsAWhatsAppProviderGoingUnhealthy(t *testing.T) {
	got := mustParse(t, gatewayBody(t, "whatsapp_provider_unhealthy")).Payload.(*panmail.PushProviderHealth)
	if got.Channel != "WHATSAPP" || got.Health != "UNHEALTHY" || got.ProviderName != "Customer care" {
		t.Errorf("payload = %+v", got)
	}
}

func TestWhatsAppConstantsMatchTheSharedFixtures(t *testing.T) {
	checkFixture(t, "whatsapp-outcomes.json", map[string]string{
		"UNSPECIFIED": string(panmail.WhatsAppOutcomeUnspecified),
		"QUEUED":      string(panmail.WhatsAppOutcomeQueued),
		"ACCEPTED":    string(panmail.WhatsAppOutcomeAccepted),
		"RETRYING":    string(panmail.WhatsAppOutcomeRetrying),
		"FAILED":      string(panmail.WhatsAppOutcomeFailed),
	})
	checkFixture(t, "whatsapp-statuses.json", map[string]string{
		"UNSPECIFIED": string(panmail.WhatsAppStatusUnspecified),
		"PENDING":     string(panmail.WhatsAppStatusPending),
		"SENT":        string(panmail.WhatsAppStatusSent),
		"DELIVERED":   string(panmail.WhatsAppStatusDelivered),
		"READ":        string(panmail.WhatsAppStatusRead),
		"FAILED":      string(panmail.WhatsAppStatusFailed),
	})
}
