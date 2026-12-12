<?php

declare(strict_types=1);

namespace Panmail;

/** What sendWhatsApp() queued. */
final class WhatsAppResult
{
    public function __construct(
        public readonly WhatsAppMessage $message,

        /**
         * A repeat of an earlier send with the same key: nothing new was
         * queued, and this is the first send's result.
         */
        public readonly bool $duplicate,
    ) {
    }
}
