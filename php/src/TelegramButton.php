<?php

declare(strict_types=1);

namespace Panmail;

/**
 * One inline button under a Telegram message. Exactly one of $url and
 * $callbackData is set: a link, or data that comes back in a
 * TELEGRAM_MESSAGE_RECEIVED webhook of type "callback" when it is pressed.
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
