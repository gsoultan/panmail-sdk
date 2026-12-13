<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The payload of TriggerEvent::WHATSAPP_ACCEPTED, WHATSAPP_FAILED and
 * WHATSAPP_STATUS. A bulk send's accepted and failed events carry the whole
 * send — $recipients and no $toNumber; every other one is one number.
 */
final class WhatsAppEvent implements WebhookPayload
{
    /** @param array<string, string> $metadata the send's own, as it was sent */
    public function __construct(
        /** What sendWhatsApp() returned; $deliveryId is this number's, empty on a bulk send's own event. */
        public readonly string $messageId,
        public readonly string $deliveryId,
        public readonly string $providerId,

        /** A WhatsAppMode constant, though the webhook spells it short. */
        public readonly string $mode,
        public readonly string $templateName,
        public readonly string $toNumber,
        public readonly string $toName,

        /** A bulk send's number of recipients. */
        public readonly int $recipients,

        /** A WhatsAppOutcome constant, though the webhook spells it short. */
        public readonly string $outcome,

        /** A WhatsAppStatus constant; UNSPECIFIED until WhatsApp has reported. */
        public readonly string $status,
        public readonly string $broadcastId,
        public readonly string $whatsappMessageId,
        public readonly int $attempts,
        public readonly string $errorMessage,
        public readonly array $metadata,
    ) {
    }
}
