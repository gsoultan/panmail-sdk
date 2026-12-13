<?php

declare(strict_types=1);

namespace Panmail;

/** How Telegram reads a message's markup. The values are the gateway's enum names. */
final class TelegramParseMode
{
    /** The text as typed. */
    public const PLAIN = 'TELEGRAM_PARSE_MODE_UNSPECIFIED';
    public const HTML = 'TELEGRAM_PARSE_MODE_HTML';
    public const MARKDOWN_V2 = 'TELEGRAM_PARSE_MODE_MARKDOWN_V2';

    private function __construct()
    {
    }
}
