<?php

declare(strict_types=1);

namespace Panmail;

/**
 * What a device token is for. The values are the gateway's enum names, as a
 * push response carries them; a push webhook's short form (ANDROID) is turned
 * into the same names.
 */
final class PushPlatform
{
    public const ANDROID = 'PUSH_PLATFORM_ANDROID';
    public const IOS = 'PUSH_PLATFORM_IOS';
    public const WEB = 'PUSH_PLATFORM_WEB';

    /**
     * A token whose platform the sender did not say, and a topic or
     * condition, which have none.
     */
    public const UNSPECIFIED = 'PUSH_PLATFORM_UNSPECIFIED';

    private function __construct()
    {
    }
}
