<?php

declare(strict_types=1);

namespace Panmail;

/** One push to one target, as the gateway has it now. */
final class PushDelivery
{
    public function __construct(
        public readonly string $id,
        public readonly string $messageId,
        public readonly string $providerId,

        /**
         * The target with a token shortened: the gateway never sends a token
         * back here. The full token is in a PushEvent.
         */
        public readonly string $targetDisplay,

        /** A PushPlatform constant. */
        public readonly string $platform,
        public readonly string $recipientId,

        /** A PushOutcome constant, or a number's decimal spelling for one the enum has no name for. */
        public readonly string $outcome,
        public readonly int $attempts,

        /** When a queued or retrying delivery is due. */
        public readonly ?\DateTimeImmutable $nextAttemptAt,

        /** FCM's or the gateway's: UNREGISTERED, UNAVAILABLE, KNOWN_INVALID. */
        public readonly string $errorCode,
        public readonly string $errorMessage,
        public readonly int $httpStatus,
        public readonly string $fcmMessageId,

        /** A token the gateway already knew was dead, so it did not call FCM for it. */
        public readonly bool $skippedKnownInvalid,
        public readonly ?\DateTimeImmutable $createdAt,
        public readonly ?\DateTimeImmutable $updatedAt,

        /**
         * What the provider answered about this delivery: at most one of each
         * kind, the newest. Only pushMessage() fills it.
         *
         * @var list<ProviderResponse>
         */
        public readonly array $responses = [],
    ) {
    }
}
