<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The payload of TriggerEvent::TELEGRAM_SENT and TELEGRAM_FAILED: what became
 * of a Telegram send to one chat.
 */
final class TelegramEvent implements WebhookPayload
{
    /** @param array<string, string> $metadata the send's own, as it was sent */
    public function __construct(
        /** What sendTelegram() returned; $deliveryId is this chat's. */
        public readonly string $messageId,
        public readonly string $deliveryId,
        public readonly string $botId,
        public readonly string $chatId,
        public readonly string $chatName,

        /** "text", "photo", "document", "video", "audio", "voice" or "animation". */
        public readonly string $type,

        /** A TelegramOutcome constant, though the webhook spells it short. */
        public readonly string $outcome,

        /** A TelegramFailure constant; UNSPECIFIED on a sent one. */
        public readonly string $failure,

        /** The message's id in the chat, once sent. */
        public readonly int $telegramMessageId,
        public readonly int $attempts,
        public readonly string $errorMessage,
        public readonly array $metadata,
    ) {
    }
}
