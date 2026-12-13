<?php

declare(strict_types=1);

namespace Panmail;

/** One chat to send a Telegram message to. */
final class TelegramRecipient
{
    /**
     * @param string $chatId The chat's numeric id — a person's user id for a private chat, a
     *                       negative id for a group — or @username for a public channel or
     *                       group. A person has to have started the bot first.
     * @param string $name   A label for the report; Telegram does not see it.
     */
    public function __construct(
        public readonly string $chatId,
        public readonly string $name = '',
    ) {
    }
}
