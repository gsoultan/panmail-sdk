<?php

declare(strict_types=1);

namespace Panmail;

/** A chat message that matched a search, with its conversation. */
final class WhatsAppSearchHit
{
    public function __construct(
        public readonly WhatsAppChatMessage $message,
        public readonly WhatsAppConversation $conversation,
    ) {
    }
}
