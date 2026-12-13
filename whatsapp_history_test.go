package panmail_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	panmail "github.com/gsoultan/panmail-sdk"
)

const windowClosedText = "whatsapp: the customer last wrote more than 24 hours ago; only an approved template can be sent now"

func TestReplyWhatsAppAfterTheWindowIsErrWhatsAppWindowClosed(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", windowClosedText)
	})
	_, err := client(t, g).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{ConversationID: "c1", Text: "Hello"})
	if !errors.Is(err, panmail.ErrWhatsAppWindowClosed) {
		t.Fatalf("err = %v, want ErrWhatsAppWindowClosed", err)
	}
	var apiErr *panmail.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "failed_precondition" {
		t.Errorf("the *APIError underneath is lost: %v", err)
	}
	if len(g.requests) != 1 {
		t.Errorf("the reply was sent %d times", len(g.requests))
	}
}

func TestReplyWhatsAppOtherRefusalIsNotAClosedWindow(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", "whatsapp: this provider is disabled")
	})
	_, err := client(t, g).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{ConversationID: "c1", Text: "Hello"})
	if err == nil || errors.Is(err, panmail.ErrWhatsAppWindowClosed) {
		t.Fatalf("err = %v, want a plain *APIError", err)
	}
}

func TestWhatsAppHistory(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{
			"number":       "6281234567890",
			"customerName": "Budi",
			"conversations": []any{map[string]any{
				"id": "c1", "providerId": "p1", "customerNumber": "6281234567890",
				"windowOpen": true, "windowClosesAt": "2026-12-02T10:00:00Z",
			}},
			"items": []any{
				map[string]any{
					"id": "d1", "providerId": "p1", "messageId": "m1",
					"direction": "WHATS_APP_DIRECTION_OUTBOUND", "type": "template",
					"text": "Hi Budi, order 1042 shipped", "templateName": "order_shipped",
					"outcome": "WHATS_APP_OUTCOME_ACCEPTED", "status": "WHATS_APP_STATUS_FAILED",
					"errorMessage": "Not on WhatsApp: this number cannot receive WhatsApp messages",
					"createdAt":    "2026-12-01T09:00:00Z",
				},
				map[string]any{
					"id": "cm1", "providerId": "p1", "conversationId": "c1",
					"direction": "WHATS_APP_DIRECTION_INBOUND", "type": "text", "text": "Where is it?",
				},
			},
		})
	})

	h, err := client(t, g).WhatsAppHistory(context.Background(), panmail.WhatsAppHistoryQuery{ProviderID: "p1", Number: " 6281234567890 ", Query: "order"})
	if err != nil {
		t.Fatalf("WhatsAppHistory: %v", err)
	}
	if got := g.requests[0].URL.Path; got != "/panmail.v1.WhatsAppService/GetWhatsAppHistory" {
		t.Errorf("path = %s", got)
	}
	if b := g.bodies[0]; b["number"] != "6281234567890" || b["providerId"] != "p1" || b["query"] != "order" {
		t.Errorf("body = %v", b)
	}
	if h.CustomerName != "Budi" || len(h.Items) != 2 || len(h.Conversations) != 1 {
		t.Fatalf("history = %+v", h)
	}
	tmpl := h.Items[0]
	if !tmpl.IsTemplate() || tmpl.TemplateName != "order_shipped" || tmpl.Status != panmail.WhatsAppStatusFailed ||
		!strings.HasPrefix(tmpl.ErrorMessage, "Not on WhatsApp") {
		t.Errorf("template item = %+v", tmpl)
	}
	if h.Items[1].Outcome != panmail.WhatsAppOutcomeUnspecified || h.Items[1].Status != panmail.WhatsAppStatusUnspecified {
		t.Errorf("a chat message's missing outcome and status = %q, %q", h.Items[1].Outcome, h.Items[1].Status)
	}
	open, until := h.WindowOpen("p1")
	if !open || !until.Equal(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("WindowOpen(p1) = %v, %v", open, until)
	}
	if open, _ := h.WindowOpen("p2"); open {
		t.Error("a number with no conversation has an open window")
	}
}

func TestWhatsAppHistoryNeedsANumber(t *testing.T) {
	g := accepts(t)
	if _, err := client(t, g).WhatsAppHistory(context.Background(), panmail.WhatsAppHistoryQuery{Number: " "}); !errors.Is(err, panmail.ErrNoWhatsAppNumber) {
		t.Fatalf("err = %v", err)
	}
	if len(g.requests) != 0 {
		t.Error("the gateway was called")
	}
}

func TestSearchWhatsApp(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"hits": []any{map[string]any{
			"message":      map[string]any{"id": "cm1", "conversationId": "c1", "text": "invoice paid", "direction": "WHATS_APP_DIRECTION_INBOUND"},
			"conversation": map[string]any{"id": "c1", "customerNumber": "6281234567890", "customerName": "Budi"},
		}}})
	})
	hits, err := client(t, g).SearchWhatsApp(context.Background(), "", "invoice", 20)
	if err != nil {
		t.Fatalf("SearchWhatsApp: %v", err)
	}
	if b := g.bodies[0]; b["query"] != "invoice" || b["pageSize"] != float64(20) || b["providerId"] != nil {
		t.Errorf("body = %v", b)
	}
	if len(hits) != 1 || hits[0].Message.Text != "invoice paid" || hits[0].Conversation.CustomerName != "Budi" ||
		hits[0].Message.Direction != panmail.WhatsAppDirectionInbound {
		t.Errorf("hits = %+v", hits)
	}
}

func TestSearchWhatsAppChecksItsBounds(t *testing.T) {
	g := accepts(t)
	c := client(t, g)
	for name, run := range map[string]func() error{
		"short query": func() error { _, err := c.SearchWhatsApp(context.Background(), "", "a", 0); return err },
		"long query": func() error {
			_, err := c.SearchWhatsApp(context.Background(), "", strings.Repeat("a", 101), 0)
			return err
		},
		"limit": func() error { _, err := c.SearchWhatsApp(context.Background(), "", "invoice", 101); return err },
	} {
		if run() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if len(g.requests) != 0 {
		t.Error("the gateway was called")
	}
}

func TestUploadWhatsAppMedia(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"url": "https://qontak.example/files/invoice.pdf"})
	})
	url, err := client(t, g).UploadWhatsAppMedia(context.Background(), "p1", "invoice.pdf", []byte("%PDF-1.7"))
	if err != nil {
		t.Fatalf("UploadWhatsAppMedia: %v", err)
	}
	if url != "https://qontak.example/files/invoice.pdf" {
		t.Errorf("url = %s", url)
	}
	b := g.bodies[0]
	if b["providerId"] != "p1" || b["fileName"] != "invoice.pdf" || b["content"] != base64.StdEncoding.EncodeToString([]byte("%PDF-1.7")) {
		t.Errorf("body = %v", b)
	}
}

func TestUploadWhatsAppMediaChecksTheFile(t *testing.T) {
	g := accepts(t)
	c := client(t, g)
	if _, err := c.UploadWhatsAppMedia(context.Background(), "", "a.pdf", []byte("x")); !errors.Is(err, panmail.ErrNoWhatsAppProviderID) {
		t.Errorf("no provider: %v", err)
	}
	if _, err := c.UploadWhatsAppMedia(context.Background(), "p1", "", []byte("x")); err == nil {
		t.Error("no file name was accepted")
	}
	if _, err := c.UploadWhatsAppMedia(context.Background(), "p1", "a.pdf", nil); err == nil {
		t.Error("an empty file was accepted")
	}
	if len(g.requests) != 0 {
		t.Error("the gateway was called")
	}
}

func TestErrWhatsAppWindowClosedSaysWhatToDo(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", windowClosedText)
	})
	_, err := client(t, g).ReplyWhatsApp(context.Background(), panmail.WhatsAppReply{ConversationID: "c1", Text: "Hello"})
	if err == nil || !strings.Contains(err.Error(), "send an approved template") || !strings.Contains(err.Error(), "24 hours ago") {
		t.Errorf("err = %v", err)
	}
}

func TestSearchWhatsAppSkipsAHitWithoutItsMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"hits": []any{
			map[string]any{"conversation": map[string]any{"id": "c1"}},
			map[string]any{"message": map[string]any{"id": "cm2", "text": "paid"}},
		}})
	})
	hits, err := client(t, g).SearchWhatsApp(context.Background(), "p1", "paid", 0)
	if err != nil {
		t.Fatalf("SearchWhatsApp: %v", err)
	}
	if b := g.bodies[0]; b["providerId"] != "p1" || b["pageSize"] != nil {
		t.Errorf("body = %v", b)
	}
	if len(hits) != 1 || hits[0].Message.ID != "cm2" || hits[0].Conversation.ID != "" ||
		hits[0].Message.Status != panmail.WhatsAppStatusUnspecified {
		t.Errorf("hits = %+v", hits)
	}
}

func TestWhatsAppReadsPassARefusalOn(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusNotFound, "not_found", "no such provider")
	})
	c := client(t, g)
	ctx := context.Background()
	for name, run := range map[string]func() error{
		"history": func() error {
			_, err := c.WhatsAppHistory(ctx, panmail.WhatsAppHistoryQuery{Number: "6281234567890"})
			return err
		},
		"search": func() error { _, err := c.SearchWhatsApp(ctx, "", "invoice", 0); return err },
		"upload": func() error { _, err := c.UploadWhatsAppMedia(ctx, "p1", "a.pdf", []byte("x")); return err },
	} {
		var apiErr *panmail.APIError
		if err := run(); !errors.As(err, &apiErr) || apiErr.Code != "not_found" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestUploadWhatsAppMediaRefusesAnAnswerWithoutTheURL(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })
	if _, err := client(t, g).UploadWhatsAppMedia(context.Background(), "p1", "a.pdf", []byte("x")); err == nil {
		t.Fatal("an answer without a URL was taken")
	}
}

func TestUploadWhatsAppMediaRefusesALargeFile(t *testing.T) {
	g := accepts(t)
	if _, err := client(t, g).UploadWhatsAppMedia(context.Background(), "p1", "a.pdf", make([]byte, 40<<20+1)); err == nil {
		t.Fatal("a file over 40 MiB was taken")
	}
	if len(g.requests) != 0 {
		t.Error("the gateway was called")
	}
}
