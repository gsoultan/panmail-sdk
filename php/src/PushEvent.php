<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The payload of TriggerEvent::PUSH_ACCEPTED, PUSH_RETRYING, PUSH_FAILED and
 * PUSH_TOKEN_INVALID: what became of one push to one target.
 */
final class PushEvent implements WebhookPayload
{
    /** @param array<string, string> $metadata the push's own, as it was sent */
    public function __construct(
        /** What sendPush() returned; $deliveryId is this target's. */
        public readonly string $messageId,
        public readonly string $deliveryId,
        public readonly string $providerId,
        public readonly string $recipientId,

        /**
         * The whole device token, on a push to devices; on PUSH_TOKEN_INVALID
         * it is the one to delete. $topic or $condition is set instead on a
         * push to those; exactly one of the three is.
         */
        public readonly string $token,
        public readonly string $topic,
        public readonly string $condition,

        /** The target as the console shows it, a token shortened. */
        public readonly string $targetDisplay,

        /** A PushPlatform constant, though the webhook spells it short. */
        public readonly string $platform,

        /** A PushOutcome constant, though the webhook spells it short. */
        public readonly string $outcome,
        public readonly int $attempts,

        /**
         * FCM's or the gateway's code and its prose; $blame says whose fix it
         * is: "token", "message", "provider" or "fcm".
         */
        public readonly string $errorCode,
        public readonly string $errorMessage,
        public readonly string $blame,
        public readonly string $fcmMessageId,

        /** When a retrying push goes again; null otherwise. */
        public readonly ?\DateTimeImmutable $nextAttemptAt,

        /** A token the gateway already knew was dead, so it did not call FCM for it. */
        public readonly bool $skippedKnownInvalid,
        public readonly array $metadata,
    ) {
    }
}
