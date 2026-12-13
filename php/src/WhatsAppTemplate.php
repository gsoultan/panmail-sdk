<?php

declare(strict_types=1);

namespace Panmail;

/**
 * A WhatsApp template as the gateway last copied it from the provider's API.
 * Only an approved one can be sent.
 */
final class WhatsAppTemplate
{
    public function __construct(
        public readonly string $id,
        public readonly string $providerId,
        public readonly string $name,
        public readonly string $language,
        public readonly string $category,

        /** The provider's word in upper case: APPROVED, PENDING, REJECTED… */
        public readonly string $status,
        public readonly string $body,

        /**
         * The provider's own JSON, empty when the template has none. A media
         * header's "format" says what headerParams a send needs.
         */
        public readonly string $headerJson,
        public readonly string $footer,
        public readonly string $buttonsJson,

        /** How many {{n}} values the body takes: each recipient's values must hold that many. */
        public readonly int $variables,
        public readonly ?\DateTimeImmutable $updatedAt,
    ) {
    }

    public function approved(): bool
    {
        return $this->status === 'APPROVED';
    }
}
