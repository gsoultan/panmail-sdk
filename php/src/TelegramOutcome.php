<?php

declare(strict_types=1);

namespace Panmail;

/** What became of a Telegram send to one chat. The values are the gateway's enum names. */
final class TelegramOutcome
{
    /** Every new delivery: sendTelegram() returns before Telegram is called. */
    public const QUEUED = 'TELEGRAM_OUTCOME_QUEUED';

    /** Telegram took it for the chat. Bots get no delivery or read receipts, so nothing comes after it. */
    public const SENT = 'TELEGRAM_OUTCOME_SENT';

    /** Telegram was busy or unreachable before the request left; it goes again at nextAttemptAt. */
    public const RETRYING = 'TELEGRAM_OUTCOME_RETRYING';

    /** Final; the delivery's failure says why. */
    public const FAILED = 'TELEGRAM_OUTCOME_FAILED';

    /** protobuf's zero value, never an outcome. */
    public const UNSPECIFIED = 'TELEGRAM_OUTCOME_UNSPECIFIED';

    private function __construct()
    {
    }
}
