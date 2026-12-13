<?php

declare(strict_types=1);

namespace Panmail;

/**
 * Why a webhook fired.
 *
 * The values are the gateway's own WebhookTriggerEvent enum names, carried
 * verbatim: it dispatches with event.String(), so what arrives in the
 * X-Panmail-Event header and the envelope's "event" field is the enum name and
 * nothing else.
 *
 * Not to be confused with Status, which names the state a message is in and is
 * what a send returns. They are different enums in the gateway and neither is a
 * superset of the other.
 */
final class TriggerEvent
{
    /**
     * MAIL_SENT through MAIL_BOUNCED are the delivery pipeline reporting what a
     * provider did.
     */
    public const MAIL_SENT = 'WEBHOOK_TRIGGER_EVENT_MAIL_SENT';
    public const MAIL_DELIVERED = 'WEBHOOK_TRIGGER_EVENT_MAIL_DELIVERED';
    public const MAIL_OPENED = 'WEBHOOK_TRIGGER_EVENT_MAIL_OPENED';
    public const MAIL_CLICKED = 'WEBHOOK_TRIGGER_EVENT_MAIL_CLICKED';
    public const MAIL_BOUNCED = 'WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED';

    /**
     * A provider refusing a send. Not MAIL_QUARANTINE_REJECTED, which is a
     * person refusing a held message — a subscriber acting on "rejected" needs
     * to know which one it received.
     */
    public const MAIL_REJECTED = 'WEBHOOK_TRIGGER_EVENT_MAIL_REJECTED';

    public const MAIL_INBOUND = 'WEBHOOK_TRIGGER_EVENT_MAIL_INBOUND';

    /**
     * A filter rule quarantined a message for review. Worth subscribing to:
     * without it a hold is silent, and a message nobody reviewed expires unseen
     * — worse than one that was refused, because nobody ever decided it.
     */
    public const MAIL_HELD = 'WEBHOOK_TRIGGER_EVENT_MAIL_HELD';

    /** The three ways a hold ends. */
    public const MAIL_RELEASED = 'WEBHOOK_TRIGGER_EVENT_MAIL_RELEASED';
    public const MAIL_QUARANTINE_REJECTED = 'WEBHOOK_TRIGGER_EVENT_MAIL_QUARANTINE_REJECTED';

    /**
     * A held message reached its retention deadline with nobody having decided.
     * This is the one to alert on: it does not say a message was refused, it
     * says a queue went unwatched.
     */
    public const MAIL_EXPIRED = 'WEBHOOK_TRIGGER_EVENT_MAIL_EXPIRED';

    /**
     * PUSH_ACCEPTED through PUSH_TOKEN_INVALID report one push to one target.
     * Accepted is FCM taking it, not the device showing it; FCM reports
     * nothing further.
     */
    public const PUSH_ACCEPTED = 'WEBHOOK_TRIGGER_EVENT_PUSH_ACCEPTED';

    /** Reserved and never sent today: FCM does not report delivery to a device. */
    public const PUSH_DELIVERED = 'WEBHOOK_TRIGGER_EVENT_PUSH_DELIVERED';

    /** A temporary failure; the push goes again at the payload's nextAttemptAt. */
    public const PUSH_RETRYING = 'WEBHOOK_TRIGGER_EVENT_PUSH_RETRYING';

    /**
     * Final: FCM refused the message, the provider is misconfigured, or the
     * retries ran out. The payload's blame says whose fix it is.
     */
    public const PUSH_FAILED = 'WEBHOOK_TRIGGER_EVENT_PUSH_FAILED';

    /**
     * A dead device token: the app was uninstalled or the token rotated. The
     * payload carries the full token to delete; the gateway will not send to
     * it again.
     */
    public const PUSH_TOKEN_INVALID = 'WEBHOOK_TRIGGER_EVENT_PUSH_TOKEN_INVALID';

    /**
     * The provider took a WhatsApp send: one event per number of a direct send, one
     * for a whole bulk send. WHATSAPP_STATUS reports what WhatsApp did next.
     */
    public const WHATSAPP_ACCEPTED = 'WEBHOOK_TRIGGER_EVENT_WHATSAPP_ACCEPTED';

    /**
     * Final: the provider refused the send, the retries ran out, or a bulk send's
     * contact list failed.
     */
    public const WHATSAPP_FAILED = 'WEBHOOK_TRIGGER_EVENT_WHATSAPP_FAILED';

    /** WhatsApp reported one recipient's message sent, delivered, read or failed. */
    public const WHATSAPP_STATUS = 'WEBHOOK_TRIGGER_EVENT_WHATSAPP_STATUS';

    /**
     * A customer wrote to one of the tenant's WhatsApp numbers. Free-text
     * replies are allowed until the payload's replyBefore.
     */
    public const WHATSAPP_MESSAGE_RECEIVED = 'WEBHOOK_TRIGGER_EVENT_WHATSAPP_MESSAGE_RECEIVED';

    /** WhatsApp's review of a template: approved or rejected. */
    public const WHATSAPP_TEMPLATE_STATUS = 'WEBHOOK_TRIGGER_EVENT_WHATSAPP_TEMPLATE_STATUS';

    /** Telegram took a send for one chat. Bots get no delivery or read receipts, so nothing follows it. */
    public const TELEGRAM_SENT = 'WEBHOOK_TRIGGER_EVENT_TELEGRAM_SENT';

    /** Final for one chat: the payload's failure says why — blocked, chat not found, retries run out…. */
    public const TELEGRAM_FAILED = 'WEBHOOK_TRIGGER_EVENT_TELEGRAM_FAILED';

    /** Someone wrote to one of the tenant's bots, edited what they wrote, or pressed an inline button. */
    public const TELEGRAM_MESSAGE_RECEIVED = 'WEBHOOK_TRIGGER_EVENT_TELEGRAM_MESSAGE_RECEIVED';

    /** The bot's standing in a chat changed: blocked or restarted, added to or removed from a group. */
    public const TELEGRAM_CHAT_STATUS = 'WEBHOOK_TRIGGER_EVENT_TELEGRAM_CHAT_STATUS';

    /**
     * A push or WhatsApp provider, or a Telegram bot, whose credentials keep
     * failing; its sends are paused, not failed, until a check passes and
     * PROVIDER_RECOVERED follows. The payload's channel says which.
     */
    public const PROVIDER_UNHEALTHY = 'WEBHOOK_TRIGGER_EVENT_PROVIDER_UNHEALTHY';
    public const PROVIDER_RECOVERED = 'WEBHOOK_TRIGGER_EVENT_PROVIDER_RECOVERED';

    /**
     * protobuf's zero value, not a reason a webhook ever fires. Here because
     * the gateway's enum has it, and a client that quietly omitted a value
     * would be the start of the two drifting.
     */
    public const UNSPECIFIED = 'WEBHOOK_TRIGGER_EVENT_UNSPECIFIED';

    private function __construct()
    {
    }
}
