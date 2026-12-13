<?php

declare(strict_types=1);

namespace Panmail\Exception;

/**
 * A free WhatsApp reply after the customer's 24-hour window: WhatsApp lets a
 * business write freely only within 24 hours of the customer's last message.
 *
 * Nothing was sent. Send an approved template with sendWhatsApp() instead;
 * whatsAppHistory() reports each conversation's windowOpen and windowClosesAt
 * beforehand. $connectCode is failed_precondition.
 */
final class WhatsAppWindowClosedException extends ApiException
{
}
