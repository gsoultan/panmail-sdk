<?php

declare(strict_types=1);

namespace Panmail;

/** A push as the gateway has it now. */
final class PushMessage
{
    /**
     * @param array<string, string> $metadata
     * @param list<PushDelivery>    $deliveries
     */
    public function __construct(
        public readonly string $id,
        public readonly string $providerId,
        public readonly string $idempotencyKey,
        public readonly string $recipientId,
        public readonly array $metadata,
        public readonly ?\DateTimeImmutable $createdAt,
        public readonly array $deliveries,
    ) {
    }
}
