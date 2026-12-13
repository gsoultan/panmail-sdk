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

        /** A TelegramFailure constant: why a failed delivery failed. */
        public readonly string $failure,
        public readonly int $attempts,

        /** When a queued or retrying delivery is due. */
        public readonly ?\DateTimeImmutable $nextAttemptAt,

        /** The message's id in its chat, once sent; 0 before. */
        public readonly int $telegramMessageId,
        public readonly int $httpStatus,
        public readonly string $errorMessage,
        public readonly ?\DateTimeImmutable $sentAt,
        public readonly ?\DateTimeImmutable $createdAt,
        public readonly ?\DateTimeImmutable $updatedAt,
    ) {
    }
}
