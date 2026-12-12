package panmail_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	panmail "github.com/gsoultan/panmail-sdk"
)

func shipped() panmail.Push {
	return panmail.Push{
		ProviderID:     "3f1c2b7a-0000-4000-8000-0000000000f1",
		IdempotencyKey: "order-1042/shipped",
		RecipientID:    "user-42",
		Devices:        []panmail.PushDevice{{Token: "fcm-token-1", Platform: panmail.PushPlatformAndroid}},
		Title:          "Your order shipped",
		Body:           "It arrives Thursday.",
	}
}

func queued(messageID string) map[string]any {
	return map[string]any{
		"messageId": messageID,
		"deliveries": []map[string]any{{
			"id":            "d1",
			"messageId":     messageID,
			"providerId":    "3f1c2b7a-0000-4000-8000-0000000000f1",
			"targetKind":    "PUSH_TARGET_KIND_TOKEN",
			"targetDisplay": "fcm-toke…oken-1",
			"platform":      "PUSH_PLATFORM_ANDROID",
			"recipientId":   "user-42",
			"outcome":       "PUSH_OUTCOME_QUEUED",
			"nextAttemptAt": "2026-12-01T10:00:02Z",
			"createdAt":     "2026-12-01T10:00:02Z",
			"updatedAt":     "2026-12-01T10:00:02Z",
		}},
	}
}

func TestSendPush(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, queued("m1"))
	})

	result, err := client(t, g).SendPush(context.Background(), shipped())
	if err != nil {
		t.Fatalf("SendPush: %v", err)
	}

	if got := g.requests[0].URL.Path; got != "/panmail.v1.PushService/SendPush" {
		t.Errorf("path = %s", got)
	}
	if got := g.requests[0].Header.Get("X-API-Key"); got != "test-key" {
		t.Errorf("X-API-Key = %q", got)
	}
	body := g.bodies[0]
	if body["idempotencyKey"] != "order-1042/shipped" || body["providerId"] != "3f1c2b7a-0000-4000-8000-0000000000f1" {
		t.Errorf("body = %v", body)
	}
	devices, _ := body["devices"].([]any)
	if len(devices) != 1 || !reflect.DeepEqual(devices[0], map[string]any{"token": "fcm-token-1", "platform": "PUSH_PLATFORM_ANDROID"}) {
		t.Errorf("devices = %v", body["devices"])
	}

	at := time.Date(2026, 12, 1, 10, 0, 2, 0, time.UTC)
	want := panmail.PushResult{
		MessageID: "m1",
		Deliveries: []panmail.PushDelivery{{
			ID: "d1", MessageID: "m1", ProviderID: "3f1c2b7a-0000-4000-8000-0000000000f1",
			TargetDisplay: "fcm-toke…oken-1", Platform: panmail.PushPlatformAndroid, RecipientID: "user-42",
			Outcome: panmail.PushOutcomeQueued, NextAttemptAt: at, CreatedAt: at, UpdatedAt: at,
		}},
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("result = %+v\nwant     %+v", result, want)
	}
}

func TestSendPushCarriesWhatItIsGiven(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, queued("m1"))
	})
	push := panmail.Push{
		ProviderID:       "p1",
		IdempotencyKey:   "k",
		Topic:            "news",
		ImageURL:         "https://cdn.example.com/a.png",
		Sound:            "default",
		AndroidChannelID: "orders",
		Data:             map[string]string{"order": "1042"},
		Attachments:      []panmail.PushAttachment{{Name: "a.mp3", URL: "https://cdn.example.com/a.mp3", MIMEType: "audio/mpeg", SizeBytes: 9007199254740993}},
		CollapseKey:      "orders",
		TTL:              time.Hour,
		AndroidPriority:  "high",
		Metadata:         map[string]string{"m": "1"},
	}

	if _, err := client(t, g).SendPush(context.Background(), push); err != nil {
		t.Fatalf("SendPush: %v", err)
	}

	body := g.bodies[0]
	for field, want := range map[string]any{
		"topic": "news", "imageUrl": "https://cdn.example.com/a.png", "sound": "default",
		"androidChannelId": "orders", "collapseKey": "orders", "ttlSeconds": float64(3600),
		"androidPriority": "high",
	} {
		if body[field] != want {
			t.Errorf("%s = %v, want %v", field, body[field], want)
		}
	}
	if _, ok := body["devices"]; ok {
		t.Errorf("a topic push sent devices: %v", body["devices"])
	}
	// An int64 goes as a string, so no reader rounds it.
	attachments := body["attachments"].([]any)
	if got := attachments[0].(map[string]any)["sizeBytes"]; got != "9007199254740993" {
		t.Errorf("sizeBytes = %v (%T)", got, got)
	}
}

func TestSendPushRefusesWhatTheGatewayWould(t *testing.T) {
	cases := map[string]func(*panmail.Push){
		"no key":       func(p *panmail.Push) { p.IdempotencyKey = "" },
		"a long key":   func(p *panmail.Push) { p.IdempotencyKey = strings.Repeat("k", 201) },
		"no provider":  func(p *panmail.Push) { p.ProviderID = "" },
		"no target":    func(p *panmail.Push) { p.Devices = nil },
		"two targets":  func(p *panmail.Push) { p.Topic = "news" },
		"no token":     func(p *panmail.Push) { p.Devices = []panmail.PushDevice{{}} },
		"http":         func(p *panmail.Push) { p.Attachments = []panmail.PushAttachment{{URL: "http://cdn.example.com/a.png"}} },
		"part seconds": func(p *panmail.Push) { p.TTL = 1500 * time.Millisecond },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, queued("m1")) })
			push := shipped()
			change(&push)

			if _, err := client(t, g).SendPush(context.Background(), push); err == nil {
				t.Fatal("SendPush accepted it")
			}
			if g.calls != 0 {
				t.Errorf("the gateway was called %d times", g.calls)
			}
		})
	}

	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, queued("m1")) })
	push := shipped()
	push.IdempotencyKey = ""
	if _, err := client(t, g).SendPush(context.Background(), push); !errors.Is(err, panmail.ErrNoPushIdempotencyKey) {
		t.Errorf("error = %v, want ErrNoPushIdempotencyKey", err)
	}
}

func TestSendPushAcceptsTheLongestKey(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, queued("m1")) })
	push := shipped()
	push.IdempotencyKey = strings.Repeat("k", 200)

	if _, err := client(t, g).SendPush(context.Background(), push); err != nil {
		t.Fatalf("SendPush: %v", err)
	}
}

func TestSendPushReportsADuplicate(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		body := queued("m_first")
		body["duplicate"] = true
		writeJSON(w, http.StatusOK, body)
	})

	result, err := client(t, g).SendPush(context.Background(), shipped())
	if err != nil {
		t.Fatalf("SendPush: %v", err)
	}
	if !result.Duplicate || result.MessageID != "m_first" {
		t.Errorf("result = %+v, want the first send marked duplicate", result)
	}
}

func TestAReusedPushKeyIsItsOwnRefusal(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusConflict, "already_exists", "idempotency key reused for a different push")
	})

	_, err := client(t, g).SendPush(context.Background(), shipped())

	var conflict *panmail.IdempotencyKeyConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("error = %v (%T), want *IdempotencyKeyConflictError", err, err)
	}
}

// failed_precondition is a suppressed recipient on the mail send. On a push it
// is the gateway unable to read the provider's credentials, and calling it a
// suppression would send the caller looking in the wrong place.
func TestAPushFailedPreconditionIsNotASuppression(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "failed_precondition", "encryption unavailable")
	})

	_, err := client(t, g).SendPush(context.Background(), shipped())

	var suppressed *panmail.SuppressedRecipientError
	if errors.As(err, &suppressed) {
		t.Fatal("a push failed_precondition was read as a suppressed recipient")
	}
	var apiErr *panmail.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "failed_precondition" {
		t.Fatalf("error = %v (%T), want the APIError", err, err)
	}
}

func TestSendPushNamesAnAuthRefusal(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusForbidden, "permission_denied", "missing scope push:send")
	})

	_, err := client(t, g).SendPush(context.Background(), shipped())

	var authErr *panmail.AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("error = %v (%T), want *AuthError", err, err)
	}
}

func TestSendPushRetriesAnUnknownOutcomeWhenAsked(t *testing.T) {
	g := flakyGateway(t, func(w http.ResponseWriter, call int) {
		if call == 1 {
			drop()
		}
		body := queued("m_first")
		body["duplicate"] = true
		writeJSON(w, http.StatusOK, body)
	})

	result, err := g.client(t, panmail.WithTransportRetries(1)).SendPush(context.Background(), shipped())
	if err != nil {
		t.Fatalf("SendPush: %v", err)
	}
	if result.MessageID != "m_first" || g.calls() != 2 {
		t.Errorf("message %q after %d calls, want m_first after 2", result.MessageID, g.calls())
	}
	for i, key := range g.sentKeys() {
		if key != "order-1042/shipped" {
			t.Errorf("attempt %d carried idempotencyKey %v", i+1, key)
		}
	}
}

func TestSendPushDoesNotRetryAnUnknownOutcomeByDefault(t *testing.T) {
	g := flakyGateway(t, func(http.ResponseWriter, int) { drop() })

	if _, err := g.client(t).SendPush(context.Background(), shipped()); err == nil {
		t.Fatal("SendPush succeeded against a gateway that hung up")
	}
	if g.calls() != 1 {
		t.Errorf("the gateway was called %d times, want 1", g.calls())
	}
}

func TestSendPushDoesNotRetryARefusal(t *testing.T) {
	g := flakyGateway(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusBadRequest, "invalid_argument", "bad token")
	})

	if _, err := g.client(t, panmail.WithTransportRetries(3)).SendPush(context.Background(), shipped()); err == nil {
		t.Fatal("SendPush succeeded against a refusal")
	}
	if g.calls() != 1 {
		t.Errorf("the gateway was called %d times, want 1", g.calls())
	}
}

func TestSendPushGivesUpWhenTheContextEnds(t *testing.T) {
	g := flakyGateway(t, func(http.ResponseWriter, int) { drop() })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := g.client(t, panmail.WithTransportRetries(100)).SendPush(ctx, shipped())
	if err == nil {
		t.Fatal("SendPush succeeded")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("SendPush outlived its context by %v", elapsed)
	}
}

func TestPushMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		delivery := queued("m1")["deliveries"].([]map[string]any)[0]
		delivery["outcome"] = "PUSH_OUTCOME_INVALID_TOKEN"
		delivery["errorCode"] = "UNREGISTERED"
		delivery["httpStatus"] = 404
		delivery["attempts"] = 1
		writeJSON(w, http.StatusOK, map[string]any{"message": map[string]any{
			"id": "m1", "providerId": "p1", "idempotencyKey": "k", "recipientId": "user-42",
			"targetKind": "PUSH_TARGET_KIND_TOKEN", "payloadJson": "{}",
			"metadata": map[string]string{"order": "1042"}, "createdAt": "2026-12-01T10:00:02Z",
			"deliveries": []any{delivery},
		}})
	})

	m, err := client(t, g).PushMessage(context.Background(), "m1")
	if err != nil {
		t.Fatalf("PushMessage: %v", err)
	}

	if got := g.requests[0].URL.Path; got != "/panmail.v1.PushService/GetPushMessage" {
		t.Errorf("path = %s", got)
	}
	if g.bodies[0]["id"] != "m1" {
		t.Errorf("body = %v", g.bodies[0])
	}
	if m.ID != "m1" || m.IdempotencyKey != "k" || m.Metadata["order"] != "1042" || len(m.Deliveries) != 1 {
		t.Fatalf("message = %+v", m)
	}
	d := m.Deliveries[0]
	if d.Outcome != panmail.PushOutcomeInvalidToken || d.ErrorCode != "UNREGISTERED" || d.HTTPStatus != 404 || d.Attempts != 1 {
		t.Errorf("delivery = %+v", d)
	}
}

func TestPushMessageNeedsAnID(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })

	if _, err := client(t, g).PushMessage(context.Background(), ""); !errors.Is(err, panmail.ErrNoPushMessageID) {
		t.Errorf("error = %v, want ErrNoPushMessageID", err)
	}
	if g.calls != 0 {
		t.Errorf("the gateway was called %d times", g.calls)
	}
}

func TestPushMessageRefusesAnAnswerWithoutTheMessage(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) { writeJSON(w, http.StatusOK, map[string]any{}) })

	if _, err := client(t, g).PushMessage(context.Background(), "m1"); err == nil {
		t.Fatal("an empty answer read as a push")
	}
}

// An unknown id is the gateway's not_found, and a read's codes mean what they
// say: it is left as the APIError.
func TestPushMessageLeavesNotFoundAsTheAPIError(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		refuse(w, http.StatusNotFound, "not_found", "push message not found")
	})

	_, err := client(t, g).PushMessage(context.Background(), "m1")

	var apiErr *panmail.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "not_found" {
		t.Fatalf("error = %v (%T), want the not_found APIError", err, err)
	}
}

// A value the gateway's enum has no name for comes through as its number, as
// a provider type does, and an absent one is the zero value's name.
func TestPushDeliveryEnumsTolerateNumbersAndAbsence(t *testing.T) {
	g := respond(t, func(w http.ResponseWriter, _ int) {
		writeJSON(w, http.StatusOK, map[string]any{"messageId": "m1", "deliveries": []any{
			map[string]any{"id": "d1", "outcome": 99},
		}})
	})

	result, err := client(t, g).SendPush(context.Background(), shipped())
	if err != nil {
		t.Fatalf("SendPush: %v", err)
	}
	d := result.Deliveries[0]
	if d.Outcome != "99" || d.Platform != panmail.PushPlatformUnspecified {
		t.Errorf("outcome %q, platform %q", d.Outcome, d.Platform)
	}
}

func TestParseWebhookReadsAnInvalidToken(t *testing.T) {
	parsed := mustParse(t, gatewayBody(t, "push_token_invalid"))

	event, ok := parsed.Payload.(*panmail.PushEvent)
	if !ok {
		t.Fatalf("payload = %T, want *PushEvent", parsed.Payload)
	}
	want := &panmail.PushEvent{
		MessageID:     "0193b2f1-0000-7000-8000-0000000000b1",
		DeliveryID:    "0193b2f1-0000-7000-8000-0000000000d1",
		ProviderID:    "3f1c2b7a-0000-4000-8000-0000000000f1",
		RecipientID:   "user-42",
		Token:         "fcm-token-abcdefghijklmnopqrstuvwxyz",
		TargetDisplay: "fcm-toke…uvwxyz",
		Platform:      panmail.PushPlatformAndroid,
		Outcome:       panmail.PushOutcomeInvalidToken,
		Attempts:      1,
		ErrorCode:     "UNREGISTERED",
		ErrorMessage:  "Requested entity was not found.",
		Blame:         "token",
		Metadata:      map[string]string{"order": "1042"},
	}
	if !reflect.DeepEqual(event, want) {
		t.Errorf("event = %+v\nwant    %+v", event, want)
	}
}

func TestParseWebhookReadsARetryingPush(t *testing.T) {
	event := mustParse(t, gatewayBody(t, "push_retrying")).Payload.(*panmail.PushEvent)

	if event.Topic != "news" || event.Token != "" {
		t.Errorf("target: topic %q, token %q", event.Topic, event.Token)
	}
	if event.Outcome != panmail.PushOutcomeRetrying || event.Blame != "fcm" {
		t.Errorf("outcome %q, blame %q", event.Outcome, event.Blame)
	}
	// A topic has no platform; that is the enum's zero, not an empty string.
	if event.Platform != panmail.PushPlatformUnspecified {
		t.Errorf("platform = %q", event.Platform)
	}
	if want := time.Unix(1764583322, 0).UTC(); !event.NextAttemptAt.Equal(want) {
		t.Errorf("NextAttemptAt = %v, want %v", event.NextAttemptAt, want)
	}
}

func TestParseWebhookReadsAnAcceptedPush(t *testing.T) {
	event := mustParse(t, gatewayBody(t, "push_accepted")).Payload.(*panmail.PushEvent)

	if event.Outcome != panmail.PushOutcomeAccepted || event.Platform != panmail.PushPlatformIOS {
		t.Errorf("outcome %q, platform %q", event.Outcome, event.Platform)
	}
	if event.FCMMessageID == "" || !event.NextAttemptAt.IsZero() {
		t.Errorf("fcm id %q, next attempt %v", event.FCMMessageID, event.NextAttemptAt)
	}
}

func TestParseWebhookReadsAProviderGoingUnhealthyAndBack(t *testing.T) {
	down := mustParse(t, gatewayBody(t, "provider_unhealthy")).Payload.(*panmail.PushProviderHealth)
	want := &panmail.PushProviderHealth{
		ProviderID:   "3f1c2b7a-0000-4000-8000-0000000000f1",
		ProviderName: "Android app",
		Channel:      "PUSH",
		Health:       "UNHEALTHY",
		Since:        time.Unix(1764583202, 0).UTC(),
		Reason:       "UNAUTHENTICATED: Request had invalid authentication credentials.",
	}
	if !reflect.DeepEqual(down, want) {
		t.Errorf("unhealthy = %+v\nwant        %+v", down, want)
	}

	up := mustParse(t, gatewayBody(t, "provider_recovered")).Payload.(*panmail.PushProviderHealth)
	if up.Health != "HEALTHY" || up.Reason != "" {
		t.Errorf("recovered = %+v", up)
	}
}

// PUSH_DELIVERED is in the enum and never sent; if it ever is, it is a push
// event like the rest.
func TestParseWebhookReadsEveryPushEventAsAPushEvent(t *testing.T) {
	for _, event := range []panmail.TriggerEvent{
		panmail.TriggerEventPushAccepted, panmail.TriggerEventPushDelivered, panmail.TriggerEventPushRetrying,
		panmail.TriggerEventPushFailed, panmail.TriggerEventPushTokenInvalid,
	} {
		parsed := mustParse(t, envelopeWith(t, event, map[string]any{"outcome": "FAILED", "attempts": 6}))
		got, ok := parsed.Payload.(*panmail.PushEvent)
		if !ok || got.Outcome != panmail.PushOutcomeFailed {
			t.Errorf("%s: payload = %#v", event, parsed.Payload)
		}
	}
}

// A full name is taken as it is, in case the gateway ever sends one.
func TestParseWebhookTakesAFullOutcomeName(t *testing.T) {
	parsed := mustParse(t, envelopeWith(t, panmail.TriggerEventPushFailed, map[string]any{
		"outcome": "PUSH_OUTCOME_FAILED", "platform": "PUSH_PLATFORM_WEB",
	}))
	event := parsed.Payload.(*panmail.PushEvent)
	if event.Outcome != panmail.PushOutcomeFailed || event.Platform != panmail.PushPlatformWeb {
		t.Errorf("outcome %q, platform %q", event.Outcome, event.Platform)
	}
}

func TestParseWebhookRefusesAPushInAShapeItCannotRead(t *testing.T) {
	for _, event := range []panmail.TriggerEvent{panmail.TriggerEventPushFailed, panmail.TriggerEventProviderUnhealthy} {
		for name, data := range map[string]any{
			"no data":    nil,
			"wrong type": map[string]any{"since": "yesterday", "attempts": "six"},
		} {
			_, err := parse(t, envelopeWith(t, event, data))
			var webhookErr *panmail.WebhookError
			if !errors.As(err, &webhookErr) {
				t.Errorf("%s, %s: error = %v (%T), want *WebhookError", event, name, err, err)
			}
		}
	}
}

// checkFixture asserts a client's constants are exactly a generated
// fixture's: none missing, none extra.
func checkFixture(t *testing.T, file string, exported map[string]string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}
	var fixture struct {
		Constants map[string]string `json:"constants"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("parsing %s: %v", file, err)
	}
	for name, want := range fixture.Constants {
		got, ok := exported[name]
		if !ok {
			t.Errorf("%s: the gateway has %s and this client does not", file, name)
		} else if got != want {
			t.Errorf("%s: %s = %q, the gateway says %q", file, name, got, want)
		}
	}
	for name := range exported {
		if _, ok := fixture.Constants[name]; !ok {
			t.Errorf("%s: this client has %s and the gateway does not", file, name)
		}
	}
}

func TestPushConstantsMatchTheSharedFixtures(t *testing.T) {
	checkFixture(t, "push-outcomes.json", map[string]string{
		"UNSPECIFIED":    string(panmail.PushOutcomeUnspecified),
		"QUEUED":         string(panmail.PushOutcomeQueued),
		"ACCEPTED":       string(panmail.PushOutcomeAccepted),
		"RETRYING":       string(panmail.PushOutcomeRetrying),
		"INVALID_TOKEN":  string(panmail.PushOutcomeInvalidToken),
		"REJECTED":       string(panmail.PushOutcomeRejected),
		"FAILED":         string(panmail.PushOutcomeFailed),
		"PROVIDER_ERROR": string(panmail.PushOutcomeProviderError),
	})
	checkFixture(t, "push-platforms.json", map[string]string{
		"UNSPECIFIED": string(panmail.PushPlatformUnspecified),
		"ANDROID":     string(panmail.PushPlatformAndroid),
		"IOS":         string(panmail.PushPlatformIOS),
		"WEB":         string(panmail.PushPlatformWeb),
	})
}

// The reusable verifier decodes through the same path, so a push reaches it
// typed as well.
func TestAWebhookVerifierReadsAPushEvent(t *testing.T) {
	body := gatewayBody(t, "push_token_invalid")
	now := time.Now()
	header := http.Header{}
	header.Set(panmail.WebhookDeliveryHeader, "delivery-1")
	header.Set(panmail.WebhookTimestampHeader, strconv.FormatInt(now.Unix(), 10))
	header.Set(panmail.WebhookSignatureHeader, signLikeTheGateway(t, webhookSecret, now.Unix(), body))

	parsed, err := panmail.NewWebhookVerifier(webhookSecret).Parse(header, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	event, ok := parsed.Payload.(*panmail.PushEvent)
	if !ok || event.Token != "fcm-token-abcdefghijklmnopqrstuvwxyz" {
		t.Errorf("payload = %#v", parsed.Payload)
	}
}
