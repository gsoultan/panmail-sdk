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

func TestValidatePush(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := queued("")
		body["deliveries"].([]map[string]any)[0]["outcome"] = "PUSH_OUTCOME_ACCEPTED"
		delete(body, "messageId")
		writeJSON(w, http.StatusOK, body)
	})

	deliveries, err := client(t, g).ValidatePush(context.Background(), shipped())
	if err != nil {
		t.Fatalf("ValidatePush: %v", err)
	}
	if got := g.requests[0].URL.Path; got != "/panmail.v1.PushService/ValidatePush" {
		t.Errorf("path = %s", got)
	}
	push, _ := g.bodies[0]["push"].(map[string]any)
	if push["idempotencyKey"] != "order-1042/shipped" || push["title"] != "Your order shipped" {
		t.Errorf("the push was not sent under push: %v", g.bodies[0])
	}
	if len(deliveries) != 1 || deliveries[0].Outcome != panmail.PushOutcomeAccepted || deliveries[0].Platform != panmail.PushPlatformAndroid {
		t.Errorf("deliveries = %+v", deliveries)
	}
}

func TestValidatePushChecksThePushFirst(t *testing.T) {
	g := accepts(t)
	push := shipped()
	push.Devices = nil
	if _, err := client(t, g).ValidatePush(context.Background(), push); err == nil {
		t.Fatal("ValidatePush took a push with no target")
	}
	if len(g.requests) != 0 {
		t.Error("the gateway was called for a push the client refuses")
	}
}

func TestValidatePushRetriesAnUnknownOutcomeWhenAsked(t *testing.T) {
	g := flakyGateway(t, func(w http.ResponseWriter, call int) {
		if call == 1 {
			drop()
		}
		writeJSON(w, http.StatusOK, map[string]any{"deliveries": []any{}})
	})
	if _, err := g.client(t, panmail.WithTransportRetries(1)).ValidatePush(context.Background(), shipped()); err != nil {
		t.Fatalf("ValidatePush: %v", err)
	}
	if g.calls() != 2 {
		t.Errorf("the gateway was called %d times, want 2", g.calls())
	}
}

func TestReplyWhatsApp(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"message": map[string]any{
			"id":             "cm1",
			"conversationId": "c1",
			"direction":      "WHATS_APP_DIRECTION_OUTBOUND",
			"senderName":     "Support",
			"type":           "text",
			"text":           "On its way.",
			"status":         "WHATS_APP_STATUS_SENT",
			"createdAt":      "2026-12-01T10:00:02Z",
		}})
	})

	got, err := client(t, g).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{ConversationID: "c1", Text: "On its way."})
	if err != nil {
		t.Fatalf("ReplyWhatsApp: %v", err)
	}
	if p := g.requests[0].URL.Path; p != "/panmail.v1.WhatsAppService/ReplyWhatsApp" {
		t.Errorf("path = %s", p)
	}
	wantBody := map[string]any{"conversationId": "c1", "type": "text", "text": "On its way."}
	if !reflect.DeepEqual(g.bodies[0], wantBody) {
		t.Errorf("body = %v", g.bodies[0])
	}
	want := panmail.WhatsAppChatMessage{
		ID: "cm1", ConversationID: "c1", Direction: panmail.WhatsAppDirectionOutbound, SenderName: "Support",
		Type: "text", Text: "On its way.", Status: panmail.WhatsAppStatusSent,
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 2, 0, time.UTC),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("message = %+v\nwant      %+v", got, want)
	}
}

func TestReplyWhatsAppSendsMedia(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"message": map[string]any{"id": "cm2", "direction": 9}})
	})
	got, err := client(t, g).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{
		ConversationID: "c1", Type: "Image", Text: "Your receipt", MediaURL: "https://cdn.example.com/r.png",
	})
	if err != nil {
		t.Fatalf("ReplyWhatsApp: %v", err)
	}
	if g.bodies[0]["type"] != "image" || g.bodies[0]["mediaUrl"] != "https://cdn.example.com/r.png" {
		t.Errorf("body = %v", g.bodies[0])
	}
	if got.Direction != "9" || got.Status != panmail.WhatsAppStatusUnspecified {
		t.Errorf("direction %q status %q", got.Direction, got.Status)
	}
}

func TestReplyWhatsAppRefusesWhatTheGatewayWould(t *testing.T) {
	cases := map[string]panmail.WhatsAppReply{
		"no conversation":     {Text: "hi"},
		"empty text":          {ConversationID: "c1", Text: "  "},
		"text with media":     {ConversationID: "c1", Text: "hi", MediaURL: "https://x.example/a.png"},
		"media without url":   {ConversationID: "c1", Type: "image"},
		"media over http":     {ConversationID: "c1", Type: "video", MediaURL: "http://x.example/a.mp4"},
		"unknown type":        {ConversationID: "c1", Type: "sticker", MediaURL: "https://x.example/a.webp"},
		"text over the limit": {ConversationID: "c1", Text: strings.Repeat("é", 4097)},
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			g := accepts(t)
			if _, err := client(t, g).ReplyWhatsApp(context.Background(), reply); err == nil {
				t.Fatal("the reply was taken")
			}
			if len(g.requests) != 0 {
				t.Error("the gateway was called")
			}
		})
	}
	if _, err := client(t, accepts(t)).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{Text: "hi"}); !errors.Is(err, panmail.ErrNoConversationID) {
		t.Errorf("err = %v, want ErrNoConversationID", err)
	}
}

func TestReplyWhatsAppLeavesTheClosedWindowAsTheAPIError(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", "the 24-hour window has closed")
	})
	_, err := client(t, g).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{ConversationID: "c1", Text: "hi"})
	var apiErr *panmail.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "failed_precondition" {
		t.Fatalf("err = %v, want the failed_precondition APIError", err)
	}
	if !errors.Is(err, panmail.ErrWhatsAppWindowClosed) {
		t.Errorf("err = %v, want ErrWhatsAppWindowClosed", err)
	}
}

func TestReplyWhatsAppIsNeverRetried(t *testing.T) {
	g := flakyGateway(t, func(http.ResponseWriter, int) { drop() })
	if _, err := g.client(t, panmail.WithTransportRetries(3)).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{ConversationID: "c1", Text: "hi"}); err == nil {
		t.Fatal("ReplyWhatsApp succeeded against a gateway that hung up")
	}
	if g.calls() != 1 {
		t.Errorf("the gateway was called %d times, want 1", g.calls())
	}
}

func TestReplyWhatsAppRefusesAnAnswerWithoutTheMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })
	if _, err := client(t, g).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{ConversationID: "c1", Text: "hi"}); err == nil {
		t.Fatal("an empty answer was taken as the reply")
	}
}

func TestWhatsAppTemplates(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"templates": []map[string]any{{
			"id": "t1", "providerId": "p1", "name": "order_shipped", "language": "en", "category": "UTILITY",
			"status": "APPROVED", "body": "Hi {{1}}, order {{2}} shipped.", "headerJson": `{"format":"IMAGE"}`,
			"footer": "Reply STOP to opt out", "variables": 2, "updatedAt": "2026-12-01T10:00:02Z",
		}, {"id": "t2", "name": "promo", "status": "PENDING"}}})
	})

	templates, err := client(t, g).WhatsAppTemplates(context.Background(), "p1")
	if err != nil {
		t.Fatalf("WhatsAppTemplates: %v", err)
	}
	if p := g.requests[0].URL.Path; p != "/panmail.v1.WhatsAppService/ListWhatsAppTemplates" {
		t.Errorf("path = %s", p)
	}
	if !reflect.DeepEqual(g.bodies[0], map[string]any{"providerId": "p1"}) {
		t.Errorf("body = %v", g.bodies[0])
	}
	if len(templates) != 2 {
		t.Fatalf("templates = %+v", templates)
	}
	first := templates[0]
	if first.Name != "order_shipped" || first.Variables != 2 || first.HeaderJSON != `{"format":"IMAGE"}` || !first.Approved() {
		t.Errorf("first = %+v", first)
	}
	if !first.UpdatedAt.Equal(time.Date(2026, 12, 1, 10, 0, 2, 0, time.UTC)) {
		t.Errorf("updatedAt = %v", first.UpdatedAt)
	}
	if templates[1].Approved() {
		t.Error("a pending template reads as approved")
	}
}

func TestWhatsAppTemplatesNeedsAProvider(t *testing.T) {
	g := accepts(t)
	if _, err := client(t, g).WhatsAppTemplates(context.Background(), ""); !errors.Is(err, panmail.ErrNoWhatsAppProviderID) {
		t.Errorf("err = %v", err)
	}
	if len(g.requests) != 0 {
		t.Error("the gateway was called")
	}
}
