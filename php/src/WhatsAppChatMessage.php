<?php

declare(strict_types=1);

namespace Panmail;

/** One message of a WhatsApp conversation. */
final class WhatsAppChatMessage
{
    public function __construct(
        public readonly string $id,
        public readonly string $conversationId,

        /** A WhatsAppDirection constant. */
        public readonly string $direction,
        public readonly string $senderName,
        public readonly string $type,
        public readonly string $text,
        public readonly string $mediaUrl,

        /**
         * A WhatsAppStatus constant: what WhatsApp reported for a reply. The
         * WHATSAPP_STATUS webhook does not carry replies.
         */
        public readonly string $status,
        public readonly string $errorMessage,
        public readonly ?\DateTimeImmutable $createdAt,
    ) {
    }
}
