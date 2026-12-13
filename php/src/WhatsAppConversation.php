<?php

declare(strict_types=1);

namespace Panmail;

/** A customer's chat with one of your WhatsApp numbers. */
final class WhatsAppConversation
{
    public function __construct(
        public readonly string $id,
        public readonly string $providerId,
        public readonly string $roomId,
        public readonly string $customerNumber,
        public readonly string $customerName,
        public readonly ?\DateTimeImmutable $lastInboundAt,
        public readonly ?\DateTimeImmutable $lastMessageAt,
        public readonly string $lastPreview,
        public readonly int $unread,

        /**
         * Whether a free reply is allowed now, until $windowClosesAt — 24
         * hours after the customer last wrote. Once it is false, only an
         * approved template reaches them: replyWhatsApp() throws
         * WhatsAppWindowClosedException.
         */
        public readonly bool $windowOpen,
        public readonly ?\DateTimeImmutable $windowClosesAt,
    ) {
    }
}
