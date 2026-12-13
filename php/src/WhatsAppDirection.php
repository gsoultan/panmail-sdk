<?php

declare(strict_types=1);

namespace Panmail;

/**
 * Who wrote a chat message. The values are the gateway's enum names; a value
 * this client has no name for keeps its decimal spelling.
 */
final class WhatsAppDirection
{
    public const INBOUND = 'WHATS_APP_DIRECTION_INBOUND';
    public const OUTBOUND = 'WHATS_APP_DIRECTION_OUTBOUND';
    public const UNSPECIFIED = 'WHATS_APP_DIRECTION_UNSPECIFIED';

    private function __construct()
    {
    }
}
