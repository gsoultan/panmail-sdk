package panmail_test

import (
	"sync"
	"testing"
	"time"

	panmail "github.com/gsoultan/panmail-sdk"
)

// A receiver verifies every delivery it gets. Budgets are the measured counts
// with no slack, so a change that adds an allocation to verifying fails here.
//
// A WebhookVerifier reuses its keyed HMAC, which leaves decoding the
// envelope and the event returned. VerifyWebhook builds the HMAC for each
// call: crypto/hmac's own state on top of those. Both were 16.
func TestVerifyingAWebhookStaysWithinItsAllocationBudget(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector adds allocations of its own")
	}
	body := webhookBody(t)
	header := webhookHeaders(t, webhookSecret, time.Now(), body)
	verifier := panmail.NewWebhookVerifier(webhookSecret)

	for _, tc := range []struct {
		name   string
		budget float64
		verify func() error
	}{
		{"WebhookVerifier.Verify", 3, func() error { _, err := verifier.Verify(header, body); return err }},
		{"VerifyWebhook", 13, func() error { _, err := panmail.VerifyWebhook(webhookSecret, header, body); return err }},
	} {
		got := testing.AllocsPerRun(200, func() {
			if err := tc.verify(); err != nil {
				t.Fatal(err)
			}
		})
		if got > tc.budget {
			t.Errorf("%s allocated %.0f times, budget %.0f", tc.name, got, tc.budget)
		}
		if got < tc.budget {
			t.Logf("%s allocated %.0f times, under its budget of %.0f: lower it to lock that in", tc.name, got, tc.budget)
		}
	}
}

func BenchmarkWebhookVerifier(b *testing.B) {
	t := &testing.T{}
	body := webhookBody(t)
	header := webhookHeaders(t, webhookSecret, time.Now(), body)
	verifier := panmail.NewWebhookVerifier(webhookSecret)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := verifier.Verify(header, body); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVerifyWebhook(b *testing.B) {
	t := &testing.T{}
	body := webhookBody(t)
	header := webhookHeaders(t, webhookSecret, time.Now(), body)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := panmail.VerifyWebhook(webhookSecret, header, body); err != nil {
			b.Fatal(err)
		}
	}
}

// The verifier is VerifyWebhook with the HMAC kept: it accepts and refuses
// exactly what VerifyWebhook does, from any number of goroutines.
func TestAWebhookVerifierAgreesWithVerifyWebhook(t *testing.T) {
	body := webhookBody(t)
	now := time.Now()
	good := webhookHeaders(t, webhookSecret, now, body)
	wrongSecret := webhookHeaders(t, "whsec_other", now, body)

	verifier := panmail.NewWebhookVerifier(webhookSecret)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				event, err := verifier.Verify(good, body)
				if err != nil || event.DeliveryID != "delivery-1" {
					t.Errorf("Verify(good) = %v, %v", event, err)
					return
				}
				if _, err := verifier.Verify(wrongSecret, body); err == nil {
					t.Error("Verify accepted a delivery signed with another secret")
					return
				}
				tampered := append([]byte(nil), body...)
				tampered[len(tampered)-2] ^= 1
				if _, err := verifier.Verify(good, tampered); err == nil {
					t.Error("Verify accepted a tampered body")
					return
				}
			}
		})
	}
	wg.Wait()

	parsed, err := verifier.Parse(good, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want, err := panmail.ParseWebhook(webhookSecret, good, body)
	if err != nil {
		t.Fatalf("ParseWebhook: %v", err)
	}
	if parsed.Webhook.Event != want.Webhook.Event || (parsed.Payload == nil) != (want.Payload == nil) {
		t.Errorf("Parse = %+v, ParseWebhook = %+v", parsed, want)
	}

	if _, err := panmail.NewWebhookVerifier("").Verify(good, body); err == nil {
		t.Error("a verifier with no secret accepted a delivery")
	}
}
