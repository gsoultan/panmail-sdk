<?php

declare(strict_types=1);

namespace Panmail;

/** One number to send a WhatsApp template to. */
final class WhatsAppRecipient
{
    /**
     * @param string       $number In international form, such as 6281234567890; "+", spaces,
     *                             dashes and brackets are allowed and dropped.
     * @param string       $name   The customer's, one line.
     * @param list<string> $values Fill the template's {{1}}, {{2}}… in order: exactly as many
     *                             as the template has. WhatsApp refuses a value with a line
     *                             break, a tab or more than four spaces in a row.
     */
    public function __construct(
        public readonly string $number,
        public readonly string $name = '',
        public readonly array $values = [],
    ) {
    }
}
