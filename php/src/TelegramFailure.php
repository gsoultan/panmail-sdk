<?php

declare(strict_types=1);

namespace Panmail;

/** Why a failed Telegram delivery failed. The values are the gateway's enum names. */
final class TelegramFailure
{
    /** The person blocked the bot, or the bot was removed from the group. */
    public const BLOCKED = 'TELEGRAM_FAILURE_BLOCKED';
    public const CHAT_NOT_FOUND = 'TELEGRAM_FAILURE_CHAT_NOT_FOUND';
    public const NOT_A_MEMBER = 'TELEGRAM_FAILURE_NOT_A_MEMBER';
    public const DEACTIVATED = 'TELEGRAM_FAILURE_DEACTIVATED';
    public const BAD_REQUEST = 'TELEGRAM_FAILURE_BAD_REQUEST';

    /** Telegram refused the bot's token; the bot is paused until it is fixed. */
    public const UNAUTHORIZED = 'TELEGRAM_FAILURE_UNAUTHORIZED';

    /** A call cut off midway: it may have gone out, and the gateway will not risk sending it twice. */
    public const UNKNOWN = 'TELEGRAM_FAILURE_UNKNOWN';

    /** The retries ran out. */
    public const GAVE_UP = 'TELEGRAM_FAILURE_GAVE_UP';

    /** No failure: the delivery has not failed. */
    public const UNSPECIFIED = 'TELEGRAM_FAILURE_UNSPECIFIED';

    private function __construct()
    {
    }
}
