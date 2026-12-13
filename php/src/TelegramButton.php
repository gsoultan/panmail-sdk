<?php

declare(strict_types=1);

namespace Panmail;

/**
 * One button under a Telegram message: exactly one of $url and $callbackData.
 * A pressed callback button comes back to the bot as TELEGRAM_MESSAGE_RECEIVED.
 */
final class TelegramButton
{
    public function __construct(
        public readonly string $text,
        public readonly string $url = '',
        public readonly string $callbackData = '',
    ) {
    }
}
