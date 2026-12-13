<?php

declare(strict_types=1);

namespace Panmail;

/** Everything said to and by one customer number, newest first. */
final class WhatsAppHistory
{
    /**
     * @param list<WhatsAppConversation> $conversations one per number of yours the customer wrote to
     * @param list<WhatsAppHistoryItem>  $items
     */
    public function __construct(
        public readonly string $number,
        public readonly string $customerName,
        public readonly array $conversations,
        public readonly array $items,
    ) {
    }

    /**
     * The open conversation through $providerId, or null when only a
     * template reaches the customer there: no conversation, or its window
     * closed. Its windowClosesAt says until when a free reply is allowed.
     */
    public function openWindow(string $providerId): ?WhatsAppConversation
    {
        foreach ($this->conversations as $c) {
            if ($c->providerId === $providerId && $c->windowOpen) {
                return $c;
            }
        }

        return null;
    }
}
