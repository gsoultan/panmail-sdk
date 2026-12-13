<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The payload of TriggerEvent::PROVIDER_UNHEALTHY and PROVIDER_RECOVERED, for
 * a push provider and, despite the name, a WhatsApp one or a Telegram bot:
 * $channel says which.
 */
final class PushProviderHealth implements WebhookPayload
{
    public function __construct(
        public readonly string $providerId,
        public readonly string $providerName,

        /** "PUSH", "WHATSAPP" or "TELEGRAM". */
        public readonly string $channel,

        /** "UNHEALTHY" or "HEALTHY", as of $since. */
        public readonly string $health,
        public readonly ?\DateTimeImmutable $since,

        /** Why it was marked unhealthy; empty on a recovery. */
        public readonly string $reason,
    ) {
    }
}
