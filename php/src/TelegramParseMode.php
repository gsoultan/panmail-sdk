<?php

declare(strict_types=1);

namespace Panmail;

/** How Telegram reads a message's formatting. The values are the gateway's enum names. */
final class TelegramParseMode
{
    public const HTML = 'TELEGRAM_PARSE_MODE_HTML';
    public const MARKDOWN_V2 = 'TELEGRAM_PARSE_MODE_MARKDOWN_V2';

    /** protobuf's zero value: the text as typed. */
    public const PLAIN = 'TELEGRAM_PARSE_MODE_UNSPECIFIED';

    private function __construct()
    {
    }
}
