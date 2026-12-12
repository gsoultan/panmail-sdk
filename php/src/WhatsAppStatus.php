<?php

declare(strict_types=1);

namespace Panmail;

/** What WhatsApp reported for an accepted message. The values are the gateway's enum names. */
final class WhatsAppStatus
{
    public const PENDING = 'WHATS_APP_STATUS_PENDING';
    public const SENT = 'WHATS_APP_STATUS_SENT';
    public const DELIVERED = 'WHATS_APP_STATUS_DELIVERED';
    public const READ = 'WHATS_APP_STATUS_READ';
    public const FAILED = 'WHATS_APP_STATUS_FAILED';

    /** Nothing reported yet. */
    public const UNSPECIFIED = 'WHATS_APP_STATUS_UNSPECIFIED';

    private function __construct()
    {
    }
}
