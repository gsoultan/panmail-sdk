<?php

declare(strict_types=1);

namespace Panmail;

/** A file uploadTelegramMedia() stored, to send by its id for the next seven days. */
final class TelegramMedia
{
    public function __construct(
        public readonly string $id,
        public readonly int $size,
    ) {
    }
}
