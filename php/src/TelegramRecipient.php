<?php

declare(strict_types=1);

namespace Panmail;

/** One chat to send a Telegram message to. */
final class TelegramRecipient
{
    /**
     * @param string $chatId A numeric chat id (negative for a group or channel), or a public
     *                       channel's @username. A person must have pressed Start on the bot first.
     * @param string $name   Yours, for the report.
     */
    public function __construct(
        public readonly string $chatId,
        public readonly string $name = '',
    ) {
    }
}
