<?php

declare(strict_types=1);

namespace Panmail;

/** A Telegram send as the gateway has it now. */
final class TelegramMessage
{
    /**
     * @param array<string, string>  $metadata
     * @param list<TelegramDelivery> $deliveries the send's first 100 chats
     */
    public function __construct(
        public readonly string $id,
        public readonly string $botId,
        public readonly string $idempotencyKey,
        public readonly string $name,

        /** A TelegramMediaType constant. */
        public readonly string $type,
        public readonly string $text,

        /** A TelegramParseMode constant. */
        public readonly string $parseMode,
        public readonly string $mediaId,
        public readonly string $mediaUrl,
        public readonly string $fileName,

        /** How many chats the send has. */
        public readonly int $recipients,
        public readonly array $metadata,
        public readonly ?\DateTimeImmutable $createdAt,
        public readonly array $deliveries,
    ) {
    }
}
