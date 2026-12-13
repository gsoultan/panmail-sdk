<?php

declare(strict_types=1);

namespace Panmail;

/** What a Telegram message carries. TEXT has no file. The values are the gateway's enum names. */
final class TelegramMediaType
{
    public const TEXT = 'TELEGRAM_MEDIA_TYPE_TEXT';
    public const PHOTO = 'TELEGRAM_MEDIA_TYPE_PHOTO';
    public const DOCUMENT = 'TELEGRAM_MEDIA_TYPE_DOCUMENT';
    public const VIDEO = 'TELEGRAM_MEDIA_TYPE_VIDEO';
    public const AUDIO = 'TELEGRAM_MEDIA_TYPE_AUDIO';
    public const VOICE = 'TELEGRAM_MEDIA_TYPE_VOICE';

    /** A GIF or a silent video. */
    public const ANIMATION = 'TELEGRAM_MEDIA_TYPE_ANIMATION';

    /** protobuf's zero value; sent, the gateway reads it as text. */
    public const UNSPECIFIED = 'TELEGRAM_MEDIA_TYPE_UNSPECIFIED';

    /** Every type a send may name. */
    public const SENDABLE = [self::TEXT, self::PHOTO, self::DOCUMENT, self::VIDEO, self::AUDIO, self::VOICE, self::ANIMATION];

    private function __construct()
    {
    }
}
