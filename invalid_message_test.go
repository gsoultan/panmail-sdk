package panmail_test

import (
	"context"
	"errors"
	"testing"

	panmail "github.com/gsoultan/panmail-sdk"
)

// TestRefusedBeforeSendingIsAnInvalidMessageError pins down that a send this
// client refuses locally can be told apart from one whose outcome is unknown.
//
// It used to be a bare errors.New, which a caller cannot branch on, so the
// only safe reading was "maybe sent": a caller guarding against duplicates
// kept its claim on a message that never left and refused every retry of it.
// PHP has always thrown InvalidMessageException here.
func TestRefusedBeforeSendingIsAnInvalidMessageError(t *testing.T) {
	ctx := context.Background()
	noText := orderShipped()
	noText.Text = ""
	photoWithoutPreview := orderShipped()
	photoWithoutPreview.Type, photoWithoutPreview.Text, photoWithoutPreview.MediaID, photoWithoutPreview.DisableLinkPreview = panmail.TelegramPhoto, "", "m", true
	noRecipient := hello()
	noRecipient.To = nil
	noPushKey := shipped()
	noPushKey.IdempotencyKey = ""
	noTemplate := invoiceReady()
	noTemplate.TemplateID = ""

	cases := map[string]func(*panmail.Client) error{
		"a message without a recipient": func(c *panmail.Client) error { _, err := c.Send(ctx, noRecipient); return err },
		"a push without a key":          func(c *panmail.Client) error { _, err := c.SendPush(ctx, noPushKey); return err },
		"a push checked without a key":  func(c *panmail.Client) error { _, err := c.ValidatePush(ctx, noPushKey); return err },
		"a Telegram text without text":  func(c *panmail.Client) error { _, err := c.SendTelegram(ctx, noText); return err },
		"a Telegram photo without a preview to turn off": func(c *panmail.Client) error {
			_, err := c.SendTelegram(ctx, photoWithoutPreview)
			return err
		},
		"a WhatsApp send without a template": func(c *panmail.Client) error { _, err := c.SendWhatsApp(ctx, noTemplate); return err },
		"a WhatsApp reply without a conversation": func(c *panmail.Client) error {
			_, err := c.ReplyWhatsApp(ctx, panmail.WhatsAppReply{Text: "hi"})
			return err
		},
	}
	for name, send := range cases {
		t.Run(name, func(t *testing.T) {
			g := accepts(t)
			err := send(client(t, g))

			var invalid *panmail.InvalidMessageError
			if !errors.As(err, &invalid) {
				t.Fatalf("error = %v (%T), want an *InvalidMessageError", err, err)
			}
			if g.calls != 0 {
				t.Errorf("the gateway was called %d times", g.calls)
			}
		})
	}
}

// TestInvalidMessageErrorKeepsTheSentinel checks that wrapping did not hide
// the sentinels callers already match with errors.Is, nor change the text.
func TestInvalidMessageErrorKeepsTheSentinel(t *testing.T) {
	send := orderShipped()
	send.IdempotencyKey = ""
	_, err := client(t, accepts(t)).SendTelegram(context.Background(), send)
	if !errors.Is(err, panmail.ErrNoTelegramIdempotencyKey) {
		t.Errorf("error = %v, want ErrNoTelegramIdempotencyKey underneath", err)
	}
	if err.Error() != panmail.ErrNoTelegramIdempotencyKey.Error() {
		t.Errorf("text = %q, want %q", err, panmail.ErrNoTelegramIdempotencyKey)
	}
}
