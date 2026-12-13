<?php

declare(strict_types=1);

namespace Panmail;

/**
 * Where one chat's Telegram delivery stands. Telegram tells a bot nothing after
 * it takes a message: there is no delivered or read. The values are the
 * gateway's enum names.
 */
final class TelegramOutcome
{
    /** Every new delivery: sendTelegram() returns before Telegram is called. */
    public const QUEUED = 'TELEGRAM_OUTCOME_QUEUED';

    /** Telegram took the message into the chat; telegramMessageId is its id there. */
    public const SENT = 'TELEGRAM_OUTCOME_SENT';

    /** A temporary error, such as Telegram's flood control; it goes again at nextAttemptAt. */
    public const RETRYING = 'TELEGRAM_OUTCOME_RETRYING';

    /** Final. The delivery's failure says why. */
    public const FAILED = 'TELEGRAM_OUTCOME_FAILED';

    /** protobuf's zero value, never an outcome. */
    public const UNSPECIFIED = 'TELEGRAM_OUTCOME_UNSPECIFIED';

    private function __construct()
    {
    }
}
