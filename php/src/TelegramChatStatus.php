<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The payload of TriggerEvent::TELEGRAM_CHAT_STATUS: the bot's standing in a
 * chat changed — a person blocked or restarted it, or a group added or
 * removed it.
 */
final class TelegramChatStatus implements WebhookPayload
{
    public function __construct(
        public readonly string $botId,
        public readonly string $conversationId,
        public readonly string $chatId,
        public readonly string $chatType,
        public readonly string $chatTitle,

        /** Telegram's: "member", "administrator", "left", "kicked"…. */
        public readonly string $oldStatus,
        public readonly string $newStatus,

        /** The bot can no longer write here. */
        public readonly bool $blocked,
        public readonly int $byId,
        public readonly string $byName,
        public readonly ?\DateTimeImmutable $changedAt,
    ) {
    }
}
