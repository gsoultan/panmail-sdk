<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The last thing a provider answered about a send, as it came, to show or log
 * when a send did not go as expected.
 *
 * Its shape is the provider's own and can change without notice: read a send's
 * outcome from the fields made for it, not from $body. The gateway keeps these
 * for a limited time, and has none for a send older than the feature.
 */
final class ProviderResponse
{
    public function __construct(
        /** A ProviderResponseKind constant. */
        public readonly string $kind,

        /** Who answered: Qontak, Meta, Twilio, Telegram, FCM, SMTP, SendGrid, Postmark, Mailgun or SES. */
        public readonly string $source,

        /** How a delivery result came: "webhook" or "broadcast log". Empty for the answer to a send. */
        public readonly string $via,

        /** The HTTP status, or the SMTP reply code. 0 for a webhook. */
        public readonly int $httpStatus,

        /**
         * JSON as the provider sent it, or plain text from one that answers in
         * text, such as an SMTP server. The gateway writes "[hidden]" over
         * tokens and secrets and cuts a body over 16 KiB, so it may not parse.
         * It can be empty: SendGrid accepts a message without a word.
         */
        public readonly string $body,
        public readonly ?\DateTimeImmutable $at,
    ) {
    }
}
