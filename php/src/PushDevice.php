<?php

declare(strict_types=1);

namespace Panmail;

/** One device token to push to. */
final class PushDevice
{
    public function __construct(
        public readonly string $token,

        /**
         * What the token is for, a PushPlatform constant. It is reported
         * back, not sent to FCM, so it may be left unspecified.
         */
        public readonly string $platform = PushPlatform::UNSPECIFIED,
    ) {
    }
}
