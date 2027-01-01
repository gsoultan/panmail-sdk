<?php

declare(strict_types=1);

namespace Panmail;

/** One chat of a Telegram send, as the gateway has it now. */
final class TelegramDelivery
{
    public function __construct(
        public readonly string $id,
        public readonly string $messageId,
        public readonly string $botId,
        public readonly string $chatId,
        public readonly string $chatName,

        /** A TelegramOutcome constant. */
        public readonly string $outcome,

        /** A TelegramFailure constant; UNSPECIFIED unless it failed. */
        public readonly string $failure,
        public readonly int $attempts,

        /** When a queued or retrying delivery is due. */
        public readonly ?\DateTimeImmutable $nextAttemptAt,

        /** Telegram's id of the message in the chat, once sent. */
        public readonly int $telegramMessageId,
        public readonly int $httpStatus,
        public readonly string $errorMessage,
        public readonly ?\DateTimeImmutable $sentAt,
        public readonly ?\DateTimeImmutable $createdAt,
        public readonly ?\DateTimeImmutable $updatedAt,

        /**
         * What the provider answered about this delivery: at most one of each
         * kind, the newest. Only telegramMessage() fills it.
         *
         * @var list<ProviderResponse>
         */
        public readonly array $responses = [],
    ) {
    }
}
