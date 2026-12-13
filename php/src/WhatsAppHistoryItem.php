<?php

declare(strict_types=1);

namespace Panmail;

/**
 * One message to or from a customer: a chat message (theirs, or a reply) or a
 * template delivery.
 */
final class WhatsAppHistoryItem
{
    public function __construct(
        public readonly string $id,

        /** Which of your numbers it went through. */
        public readonly string $providerId,

        /** Set for a chat message. */
        public readonly string $conversationId,

        /** Set for a template delivery: the send it belongs to. */
        public readonly string $messageId,

        /** A WhatsAppDirection constant. */
        public readonly string $direction,

        /** text, image, document, audio, video, or template. */
        public readonly string $type,
        public readonly string $text,
        public readonly string $mediaUrl,
        public readonly string $templateName,

        /** A WhatsAppOutcome constant; unspecified for a chat message. */
        public readonly string $outcome,

        /** A WhatsAppStatus constant. */
        public readonly string $status,
        public readonly string $errorMessage,
        public readonly ?\DateTimeImmutable $createdAt,
    ) {
    }

    public function isTemplate(): bool
    {
        return $this->type === 'template';
    }
}
