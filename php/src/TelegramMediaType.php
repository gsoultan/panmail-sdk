<?php

declare(strict_types=1);

namespace Panmail;

/** What a Telegram send is: text, or a file of a kind. The values are the gateway's enum names. */
final class TelegramMediaType
{
    public const TEXT = 'TELEGRAM_MEDIA_TYPE_TEXT';
    public const PHOTO = 'TELEGRAM_MEDIA_TYPE_PHOTO';
    public const DOCUMENT = 'TELEGRAM_MEDIA_TYPE_DOCUMENT';
    public const VIDEO = 'TELEGRAM_MEDIA_TYPE_VIDEO';
    public const AUDIO = 'TELEGRAM_MEDIA_TYPE_AUDIO';
    public const VOICE = 'TELEGRAM_MEDIA_TYPE_VOICE';
    public const ANIMATION = 'TELEGRAM_MEDIA_TYPE_ANIMATION';

    /** protobuf's zero value. Sent, the gateway refuses it. */
    public const UNSPECIFIED = 'TELEGRAM_MEDIA_TYPE_UNSPECIFIED';

    private function __construct()
    {
    }
}
