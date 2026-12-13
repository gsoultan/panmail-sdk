<?php

declare(strict_types=1);

namespace Panmail;

/** Whether the provider (Qontak, Meta or Twilio) took a send to one number. The values are the gateway's enum names. */
final class WhatsAppOutcome
{
    /** Every new direct delivery: sendWhatsApp() returns before the provider is called. */
    public const QUEUED = 'WHATS_APP_OUTCOME_QUEUED';

    /** The provider took it. What WhatsApp did next is the delivery's status. */
    public const ACCEPTED = 'WHATS_APP_OUTCOME_ACCEPTED';

    /** The provider was busy or unreachable before the request left; it goes again at nextAttemptAt. */
    public const RETRYING = 'WHATS_APP_OUTCOME_RETRYING';

    /**
     * Final: the provider refused it, the retries ran out, or the outcome is unknown
     * and the gateway will not risk sending it twice. errorMessage says which.
     */
    public const FAILED = 'WHATS_APP_OUTCOME_FAILED';

    /** protobuf's zero value, never an outcome. */
    public const UNSPECIFIED = 'WHATS_APP_OUTCOME_UNSPECIFIED';

    private function __construct()
    {
    }
}
