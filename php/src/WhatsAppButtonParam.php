<?php

declare(strict_types=1);

namespace Panmail;

/** One value for a template's button, such as the variable part of a URL button. */
final class WhatsAppButtonParam
{
    public function __construct(
        public readonly string $index,
        public readonly string $type,
        public readonly string $value,
    ) {
    }
}
