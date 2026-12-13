<?php

declare(strict_types=1);

namespace Panmail;

/** Why a Telegram delivery failed, read from Telegram's answer. The values are the gateway's enum names. */
final class TelegramFailure
{
    /** The person blocked the bot. */
    public const BLOCKED = 'TELEGRAM_FAILURE_BLOCKED';

    /** No such chat, or the bot was never started there. */
    public const CHAT_NOT_FOUND = 'TELEGRAM_FAILURE_CHAT_NOT_FOUND';

    /** The bot was removed from the group or channel, or may not post there. */
    public const NOT_A_MEMBER = 'TELEGRAM_FAILURE_NOT_A_MEMBER';

    /** The person's account was deleted. */
    public const DEACTIVATED = 'TELEGRAM_FAILURE_DEACTIVATED';

    /** Telegram refused the message itself. */
    public const BAD_REQUEST = 'TELEGRAM_FAILURE_BAD_REQUEST';

    /** Telegram refused the bot's token. */
    public const UNAUTHORIZED = 'TELEGRAM_FAILURE_UNAUTHORIZED';

    /** The answer never came; the gateway does not send again, which could post it twice. */
    public const UNKNOWN = 'TELEGRAM_FAILURE_UNKNOWN';

    /** Retries ran out. */
    public const GAVE_UP = 'TELEGRAM_FAILURE_GAVE_UP';

    /** No failure. */
    public const UNSPECIFIED = 'TELEGRAM_FAILURE_UNSPECIFIED';

    private function __construct()
    {
    }
}
