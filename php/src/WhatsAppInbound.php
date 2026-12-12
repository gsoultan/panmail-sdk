<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The payload of TriggerEvent::WHATSAPP_MESSAGE_RECEIVED: a customer writing
 * to one of the tenant's numbers.
 */
final class WhatsAppInbound implements WebhookPayload
{
    public function __construct(
        public readonly string $providerId,
        public readonly string $conversationId,
        public readonly string $messageId,
        public readonly string $roomId,

        /** The customer's number, and what WhatsApp calls them. */
        public readonly string $from,
        public readonly string $name,

        /** "text", "image", "document", "audio", "video" or another WhatsApp type; $mediaUrl is set for media. */
        public readonly string $type,
        public readonly string $text,
        public readonly string $mediaUrl,

        /** When WhatsApp's 24-hour window closes: free-text replies until then, a template after. */
        public readonly ?\DateTimeImmutable $replyBefore,
        public readonly ?\DateTimeImmutable $receivedAt,
    ) {
    }
}
