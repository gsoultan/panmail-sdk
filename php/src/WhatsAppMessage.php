<?php

declare(strict_types=1);

namespace Panmail;

/** A WhatsApp send as the gateway has it now. */
final class WhatsAppMessage
{
    /**
     * @param array<string, string>  $metadata
     * @param list<WhatsAppDelivery> $deliveries
     * @param list<ProviderResponse> $responses  what the provider answered to a bulk send as a whole;
     *                                           only whatsAppMessage() fills it
     */
    public function __construct(
        public readonly string $id,
        public readonly string $providerId,
        public readonly string $idempotencyKey,
        public readonly string $name,

        /** A WhatsAppMode constant. */
        public readonly string $mode,
        public readonly string $templateId,
        public readonly string $templateName,
        public readonly string $language,

        /** How many numbers the send has. */
        public readonly int $recipients,

        /**
         * A bulk send's Qontak broadcast and how far it got:
         * WHATS_APP_BULK_STATE_UPLOADING, IMPORTING, SENT or FAILED.
         */
        public readonly string $broadcastId,
        public readonly string $bulkState,
        public readonly string $bulkError,
        public readonly ?\DateTimeImmutable $sendAt,
        public readonly array $metadata,
        public readonly ?\DateTimeImmutable $createdAt,
        public readonly array $deliveries,
        public readonly array $responses = [],
    ) {
    }
}
