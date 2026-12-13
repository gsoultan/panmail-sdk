package panmail

// TriggerEvent is why a webhook fired.
//
// The values are the gateway's own WebhookTriggerEvent enum names, carried
// verbatim: it dispatches with event.String(), so what arrives in the
// X-Panmail-Event header and the envelope's "event" field is the enum name and
// nothing else. Comparing against these constants is comparing against exactly
// what the gateway sent.
//
// Not to be confused with Status, which names the state a message is in and is
// what a send returns. They are different enums in the gateway and neither is a
// superset of the other.
type TriggerEvent string

const (
	// TriggerEventMailSent through TriggerEventMailInbound are the delivery
	// pipeline reporting what a provider did.
	TriggerEventMailSent      TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_SENT"
	TriggerEventMailDelivered TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_DELIVERED"
	TriggerEventMailOpened    TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_OPENED"
	TriggerEventMailClicked   TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_CLICKED"
	TriggerEventMailBounced   TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED"

	// TriggerEventMailRejected is a provider refusing a send. It is not
	// TriggerEventMailQuarantineRejected, which is a person refusing a held
	// message — a subscriber acting on "rejected" needs to know which it got.
	TriggerEventMailRejected TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_REJECTED"

	TriggerEventMailInbound TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_INBOUND"

	// TriggerEventMailHeld is a filter rule quarantining a message for review.
	// Worth subscribing to: without it a hold is silent, and a message nobody
	// reviewed expires unseen, which is worse than one that was refused because
	// nobody ever decided it.
	TriggerEventMailHeld TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_HELD"

	// The three ways a hold ends.
	TriggerEventMailReleased           TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_RELEASED"
	TriggerEventMailQuarantineRejected TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_QUARANTINE_REJECTED"

	// TriggerEventMailExpired is a held message reaching its retention
	// deadline with nobody having decided. This is the one to alert on: it does
	// not say a message was refused, it says a queue went unwatched.
	TriggerEventMailExpired TriggerEvent = "WEBHOOK_TRIGGER_EVENT_MAIL_EXPIRED"

	// TriggerEventPushAccepted through TriggerEventPushTokenInvalid report
	// one push to one target. Accepted is FCM taking it, not the device
	// showing it; FCM reports nothing further.
	TriggerEventPushAccepted TriggerEvent = "WEBHOOK_TRIGGER_EVENT_PUSH_ACCEPTED"

	// TriggerEventPushDelivered is reserved and never sent today: FCM does
	// not report delivery to a device. Here because the gateway's enum has
	// it.
	TriggerEventPushDelivered TriggerEvent = "WEBHOOK_TRIGGER_EVENT_PUSH_DELIVERED"

	// TriggerEventPushRetrying is a temporary failure; the push goes again
	// at the payload's NextAttemptAt.
	TriggerEventPushRetrying TriggerEvent = "WEBHOOK_TRIGGER_EVENT_PUSH_RETRYING"

	// TriggerEventPushFailed is final: FCM refused the message, the provider
	// is misconfigured, or the retries ran out. The payload's Blame says
	// whose fix it is.
	TriggerEventPushFailed TriggerEvent = "WEBHOOK_TRIGGER_EVENT_PUSH_FAILED"

	// TriggerEventPushTokenInvalid is a dead device token: the app was
	// uninstalled or the token rotated. The payload carries the full token
	// to delete; the gateway will not send to it again.
	TriggerEventPushTokenInvalid TriggerEvent = "WEBHOOK_TRIGGER_EVENT_PUSH_TOKEN_INVALID"

	// TriggerEventWhatsAppAccepted is Qontak taking a WhatsApp send: one
	// event per number of a direct send, one for a whole bulk send.
	// TriggerEventWhatsAppStatus reports what WhatsApp did next.
	TriggerEventWhatsAppAccepted TriggerEvent = "WEBHOOK_TRIGGER_EVENT_WHATSAPP_ACCEPTED"

	// TriggerEventWhatsAppFailed is final: Qontak refused the send, the
	// retries ran out, or a bulk send's contact list failed.
	TriggerEventWhatsAppFailed TriggerEvent = "WEBHOOK_TRIGGER_EVENT_WHATSAPP_FAILED"

	// TriggerEventWhatsAppStatus is WhatsApp reporting one recipient's
	// message sent, delivered, read or failed.
	TriggerEventWhatsAppStatus TriggerEvent = "WEBHOOK_TRIGGER_EVENT_WHATSAPP_STATUS"

	// TriggerEventWhatsAppMessageReceived is a customer writing to one of
	// the tenant's WhatsApp numbers. Free-text replies are allowed until the
	// payload's ReplyBefore.
	TriggerEventWhatsAppMessageReceived TriggerEvent = "WEBHOOK_TRIGGER_EVENT_WHATSAPP_MESSAGE_RECEIVED"

	// TriggerEventWhatsAppTemplateStatus is WhatsApp's review of a template:
	// approved or rejected.
	TriggerEventWhatsAppTemplateStatus TriggerEvent = "WEBHOOK_TRIGGER_EVENT_WHATSAPP_TEMPLATE_STATUS"

	// TriggerEventTelegramSent is Telegram taking a send for one chat. Bots
	// get no delivery or read receipts, so nothing follows it.
	TriggerEventTelegramSent TriggerEvent = "WEBHOOK_TRIGGER_EVENT_TELEGRAM_SENT"

	// TriggerEventTelegramFailed is final for one chat: the payload's Failure
	// says why — blocked, chat not found, retries run out….
	TriggerEventTelegramFailed TriggerEvent = "WEBHOOK_TRIGGER_EVENT_TELEGRAM_FAILED"

	// TriggerEventTelegramMessageReceived is someone writing to one of the
	// tenant's bots, editing what they wrote, or pressing an inline button.
	TriggerEventTelegramMessageReceived TriggerEvent = "WEBHOOK_TRIGGER_EVENT_TELEGRAM_MESSAGE_RECEIVED"

	// TriggerEventTelegramChatStatus is the bot's standing in a chat
	// changing: blocked or restarted by a person, added to or removed from a
	// group.
	TriggerEventTelegramChatStatus TriggerEvent = "WEBHOOK_TRIGGER_EVENT_TELEGRAM_CHAT_STATUS"

	// TriggerEventProviderUnhealthy is a push or WhatsApp provider, or a
	// Telegram bot, whose credentials keep failing; its sends are paused, not
	// failed, until a check passes and TriggerEventProviderRecovered follows.
	// The payload's Channel says which.
	TriggerEventProviderUnhealthy TriggerEvent = "WEBHOOK_TRIGGER_EVENT_PROVIDER_UNHEALTHY"
	TriggerEventProviderRecovered TriggerEvent = "WEBHOOK_TRIGGER_EVENT_PROVIDER_RECOVERED"

	// TriggerEventUnspecified is protobuf's zero value, not a reason a webhook
	// ever fires. Here because the gateway's enum has it, and a client that
	// quietly omitted a value would be the start of the two drifting.
	TriggerEventUnspecified TriggerEvent = "WEBHOOK_TRIGGER_EVENT_UNSPECIFIED"
)
