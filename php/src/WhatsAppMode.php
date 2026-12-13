<?php

declare(strict_types=1);

namespace Panmail;

/** How a WhatsApp send goes out. The values are the gateway's enum names. */
final class WhatsAppMode
{
    /**
     * The gateway sends to each number itself, within the number's rate
     * limit, with one delivery per number.
     */
    public const DIRECT = 'WHATS_APP_SEND_MODE_DIRECT';

    /**
     * One Qontak broadcast made from the whole list, for thousands of
     * numbers. Qontak takes one every five minutes per organization. Qontak
     * providers only: Meta and Twilio refuse it.
     */
    public const BULK = 'WHATS_APP_SEND_MODE_BULK';

    /** protobuf's zero value. Sent, the gateway refuses it. */
    public const UNSPECIFIED = 'WHATS_APP_SEND_MODE_UNSPECIFIED';

    private function __construct()
    {
    }
}
