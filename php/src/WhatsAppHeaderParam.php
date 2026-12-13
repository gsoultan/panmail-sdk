<?php

declare(strict_types=1);

namespace Panmail;

/** One value for a template's header: for a media header, "url" and, for a document, "filename". */
final class WhatsAppHeaderParam
{
    public function __construct(
        public readonly string $key,
        public readonly string $value,
    ) {
    }
}
