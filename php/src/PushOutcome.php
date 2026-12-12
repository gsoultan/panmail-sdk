<?php

declare(strict_types=1);

namespace Panmail;

/**
 * What became of one push to one target. The values are the gateway's enum
 * names; a push webhook's short form (ACCEPTED) is turned into the same names.
 */
final class PushOutcome
{
    /** Every new delivery: sendPush() returns before FCM is called. */
    public const QUEUED = 'PUSH_OUTCOME_QUEUED';

    /** FCM took the push. Not the device showing it: FCM reports nothing further. */
    public const ACCEPTED = 'PUSH_OUTCOME_ACCEPTED';

    /** A temporary failure; the gateway tries again at the delivery's nextAttemptAt. */
    public const RETRYING = 'PUSH_OUTCOME_RETRYING';

    /** A dead device token. Delete it: the gateway will not send to it again. */
    public const INVALID_TOKEN = 'PUSH_OUTCOME_INVALID_TOKEN';

    /**
     * FCM refusing the message itself, which no retry fixes; FAILED is the
     * retries running out, and PROVIDER_ERROR the provider's credentials or
     * project being wrong.
     */
    public const REJECTED = 'PUSH_OUTCOME_REJECTED';
    public const FAILED = 'PUSH_OUTCOME_FAILED';
    public const PROVIDER_ERROR = 'PUSH_OUTCOME_PROVIDER_ERROR';

    /** protobuf's zero value, never an outcome. */
    public const UNSPECIFIED = 'PUSH_OUTCOME_UNSPECIFIED';

    private function __construct()
    {
    }
}
