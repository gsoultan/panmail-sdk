<?php

declare(strict_types=1);

namespace Panmail;

/** One number of a WhatsApp send, as the gateway has it now. */
final class WhatsAppDelivery
{
    public function __construct(
        public readonly string $id,
        public readonly string $messageId,
        public readonly string $providerId,
        public readonly string $toNumber,
        public readonly string $toName,

        /** A WhatsAppOutcome constant: whether the provider took it. */
        public readonly string $outcome,

        /** A WhatsAppStatus constant: what WhatsApp reported next. */
        public readonly string $status,
        public readonly ?\DateTimeImmutable $statusAt,
        public readonly int $attempts,

        /** When a queued or retrying delivery is due. */
        public readonly ?\DateTimeImmutable $nextAttemptAt,

        /** The provider's id for the send (Qontak broadcast, Meta wamid or Twilio SID) and WhatsApp's own message id. */
        public readonly string $broadcastId,
        public readonly string $whatsappMessageId,
        public readonly int $httpStatus,
        public readonly string $errorMessage,
        public readonly ?\DateTimeImmutable $createdAt,
        public readonly ?\DateTimeImmutable $updatedAt,

        /**
         * What the provider answered about this delivery: at most one of each
         * kind, the newest. Only whatsAppMessage() fills it.
         *
         * @var list<ProviderResponse>
         */
        public readonly array $responses = [],
    ) {
    }
}
