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

// answers is a delivery's responses as the gateway writes them: a webhook has
// no status, so protobuf JSON leaves it out.
func answers() []map[string]any {
	return []map[string]any{
		{
			"kind": "PROVIDER_RESPONSE_KIND_SEND", "source": "Meta", "httpStatus": 200,
			"body": `{"messages":[{"id":"wamid.1"}]}`, "at": "2026-12-31T08:35:41Z",
		},
		{
			"kind": "PROVIDER_RESPONSE_KIND_DELIVERY", "source": "Meta", "via": "webhook",
			"body": `{"status":"delivered"}`, "at": "2026-12-31T08:35:44Z",
		},
	}
}

func wantAnswers() []panmail.ProviderResponse {
	return []panmail.ProviderResponse{
		{
			Kind: panmail.ProviderResponseSend, Source: "Meta", HTTPStatus: 200,
			Body: `{"messages":[{"id":"wamid.1"}]}`, At: time.Date(2026, 12, 31, 8, 35, 41, 0, time.UTC),
		},
		{
			Kind: panmail.ProviderResponseDelivery, Source: "Meta", Via: "webhook",
			Body: `{"status":"delivered"}`, At: time.Date(2026, 12, 31, 8, 35, 44, 0, time.UTC),
		},
	}
}

func TestReadingASendBackCarriesProviderResponses(t *testing.T) {
	message := map[string]any{
		"id":         "m1",
		"responses":  answers()[:1],
		"deliveries": []map[string]any{{"id": "d1", "responses": answers()}, {"id": "d2"}},
	}
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"message": message})
	})
	c, ctx := client(t, g), context.Background()

	wa, err := c.WhatsAppMessage(ctx, "m1")
	if err != nil {
		t.Fatalf("WhatsAppMessage: %v", err)
	}
	tg, err := c.TelegramMessage(ctx, "m1")
	if err != nil {
		t.Fatalf("TelegramMessage: %v", err)
	}
	push, err := c.PushMessage(ctx, "m1")
	if err != nil {
		t.Fatalf("PushMessage: %v", err)
	}

	for name, got := range map[string][2][]panmail.ProviderResponse{
		"whatsapp": {wa.Deliveries[0].Responses, wa.Deliveries[1].Responses},
		"telegram": {tg.Deliveries[0].Responses, tg.Deliveries[1].Responses},
		"push":     {push.Deliveries[0].Responses, push.Deliveries[1].Responses},
	} {
		if !reflect.DeepEqual(got[0], wantAnswers()) {
			t.Errorf("%s responses = %+v", name, got[0])
		}
		if len(got[1]) != 0 {
			t.Errorf("%s: a delivery with none has %+v", name, got[1])
		}
	}
	if !reflect.DeepEqual(wa.Responses, wantAnswers()[:1]) {
		t.Errorf("bulk responses = %+v", wa.Responses)
	}
}

func TestEventResponses(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"event": map[string]any{"id": "ev_1"}, "responses": answers()})
	})

	got, err := client(t, g).EventResponses(context.Background(), "ev_1")
	if err != nil {
		t.Fatalf("EventResponses: %v", err)
	}
	if !reflect.DeepEqual(got, wantAnswers()) {
		t.Errorf("responses = %+v", got)
	}
	if p := g.requests[0].URL.Path; p != "/panmail.v1.EventService/GetEvent" {
		t.Errorf("path = %s", p)
	}
	if want := map[string]any{"id": "ev_1", "omitMessage": true}; !reflect.DeepEqual(g.bodies[0], want) {
		t.Errorf("body = %v, want %v", g.bodies[0], want)
	}
}

// A gateway without the feature answers with the event alone.
func TestEventResponsesIsEmptyWhenTheGatewayHasNone(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"event": map[string]any{"id": "ev_1"}})
	})
	got, err := client(t, g).EventResponses(context.Background(), "ev_1")
	if err != nil || len(got) != 0 {
		t.Errorf("responses = %+v, %v", got, err)
	}
}

func TestEventResponsesNeedsAnID(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })
	if _, err := client(t, g).EventResponses(context.Background(), ""); !errors.Is(err, panmail.ErrNoEventID) {
		t.Errorf("error = %v, want ErrNoEventID", err)
	}
	if g.calls != 0 {
		t.Errorf("the gateway was called %d times", g.calls)
	}
}

func TestEventResponsesNeedsTheEventsReadScope(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": "permission_denied", "message": "requires scope events:read"})
	})
	_, err := client(t, g).EventResponses(context.Background(), "ev_1")
	var auth *panmail.AuthError
	if !errors.As(err, &auth) || !strings.Contains(err.Error(), "events:read") {
		t.Errorf("error = %v, want an AuthError naming the scope", err)
	}
}

func TestProviderResponseKindsMatchTheSharedFixture(t *testing.T) {
	checkFixture(t, "provider-response-kinds.json", map[string]string{
		"UNSPECIFIED": string(panmail.ProviderResponseUnspecified),
		"SEND":        string(panmail.ProviderResponseSend),
		"DELIVERY":    string(panmail.ProviderResponseDelivery),
	})
}
