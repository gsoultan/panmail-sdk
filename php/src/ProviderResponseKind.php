<?php

declare(strict_types=1);

namespace Panmail;

/** What a ProviderResponse answered. The values are the gateway's enum names. */
final class ProviderResponseKind
{
    /** The provider's answer to the send. */
    public const SEND = 'PROVIDER_RESPONSE_KIND_SEND';

    /** What the provider later said became of the message. WhatsApp and email only. */
    public const DELIVERY = 'PROVIDER_RESPONSE_KIND_DELIVERY';

    /** The zero value protobuf requires. */
    public const UNSPECIFIED = 'PROVIDER_RESPONSE_KIND_UNSPECIFIED';

    private function __construct()
    {
    }
}
