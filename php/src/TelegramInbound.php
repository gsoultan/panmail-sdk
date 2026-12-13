<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The payload of TriggerEvent::TELEGRAM_MESSAGE_RECEIVED: someone writing to
 * one of the tenant's bots, editing what they wrote, or pressing one of its
 * inline buttons.
 */
final class TelegramInbound implements WebhookPayload
{
    public function __construct(
        public readonly string $botId,
        public readonly string $conversationId,

        /** The gateway's id for this entry of the chat's history. */
        public readonly string $messageId,
        public readonly string $chatId,

        /** "private", "group", "supergroup" or "channel". */
        public readonly string $chatType,
        public readonly string $chatTitle,
        public readonly int $fromId,
        public readonly string $fromName,
        public readonly string $fromUsername,

        /** "text", "photo", "document"… or "callback" for a button press, whose data is $callbackData. */
        public readonly string $type,
        public readonly string $text,
        public readonly string $callbackData,

        /**
         * The message's id in the chat; for a button press, the id of the
         * message the button was under.
         */
        public readonly int $telegramMessageId,
        public readonly int $replyToMessageId,
        public readonly bool $hasFile,
        public readonly string $fileName,
        public readonly string $mimeType,

        /** An edit of a message already received. */
        public readonly bool $edited,
        public readonly ?\DateTimeImmutable $receivedAt,
    ) {
    }
}
