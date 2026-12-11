<?php

declare(strict_types=1);

namespace Panmail;

/** What sendPush() queued. */
final class PushResult
{
    /** @param list<PushDelivery> $deliveries one per target */
    public function __construct(
        /** Identifies the push in pushMessage() and in every webhook. */
        public readonly string $messageId,
        public readonly array $deliveries,

        /**
         * A repeat of an earlier push with the same key: nothing new was
         * queued, and this is the first send's result.
         */
        public readonly bool $duplicate,
    ) {
    }
}
