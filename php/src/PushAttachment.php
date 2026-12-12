<?php

declare(strict_types=1);

namespace Panmail;

/**
 * Something for the app to fetch — a picture, a sound — by URL. FCM carries no
 * bytes; the gateway puts the list in the push's data under the key
 * "attachments".
 */
final class PushAttachment
{
    public function __construct(
        /** Must be https. */
        public readonly string $url,
        public readonly string $name = '',
        public readonly string $mimeType = '',
        public readonly int $sizeBytes = 0,
    ) {
    }
}
