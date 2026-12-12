<?php

declare(strict_types=1);

namespace Panmail;

use Panmail\Exception\InvalidMessageException;

/** One WhatsApp template send to one number or many. */
final class WhatsApp
{
    /** The gateway's bound on a WhatsApp idempotency key, in bytes. */
    private const MAX_IDEMPOTENCY_KEY_LENGTH = 200;

    /**
     * @param string                    $providerId     The WhatsApp number to send from.
     * @param string                    $templateId     An approved template of that number's, as the gateway stores it.
     * @param string                    $idempotencyKey Required, at most 200 bytes. The gateway answers a repeat with the
     *                                                  same key and the same send with the first send's result, and with
     *                                                  an IdempotencyKeyConflictException when the send differs. The
     *                                                  gateway would make one up; this client refuses instead, so that a
     *                                                  repeat after an unknown outcome is never a second send.
     * @param list<WhatsAppRecipient>   $recipients
     * @param string                    $mode           A WhatsAppMode constant; empty is DIRECT.
     * @param string                    $language       The template's language, such as "id"; empty takes the template's.
     * @param string                    $name           For finding the send later.
     * @param string                    $headerFormat   IMAGE, VIDEO, DOCUMENT or TEXT, needed only with $headerParams.
     * @param list<WhatsAppHeaderParam> $headerParams
     * @param list<WhatsAppButtonParam> $buttons
     * @param ?\DateTimeInterface       $sendAt         Schedules a bulk send, at most 30 days ahead. A direct send goes now.
     * @param array<string, string>     $metadata       Yours, echoed back in every webhook for this send.
     */
    public function __construct(
        public readonly string $providerId,
        public readonly string $templateId,
        public readonly string $idempotencyKey,
        public readonly array $recipients,
        public readonly string $mode = '',
        public readonly string $language = '',
        public readonly string $name = '',
        public readonly string $headerFormat = '',
        public readonly array $headerParams = [],
        public readonly array $buttons = [],
        public readonly ?\DateTimeInterface $sendAt = null,
        public readonly array $metadata = [],
    ) {
    }

    /**
     * The request in protobuf JSON.
     *
     * @return array<string, mixed>
     *
     * @throws InvalidMessageException what the gateway would refuse
     */
    public function toArray(): array
    {
        if ($this->idempotencyKey === '') {
            throw new InvalidMessageException('panmail: a WhatsApp send needs an idempotency key');
        }
        if (strlen($this->idempotencyKey) > self::MAX_IDEMPOTENCY_KEY_LENGTH) {
            throw new InvalidMessageException(
                'panmail: a WhatsApp idempotency key is ' . strlen($this->idempotencyKey)
                . ' bytes; the gateway takes at most ' . self::MAX_IDEMPOTENCY_KEY_LENGTH
            );
        }
        if ($this->providerId === '') {
            throw new InvalidMessageException('panmail: a WhatsApp send needs a provider id');
        }
        if ($this->templateId === '') {
            throw new InvalidMessageException('panmail: a WhatsApp send needs a template id');
        }
        if ($this->recipients === []) {
            throw new InvalidMessageException('panmail: a WhatsApp send needs at least one recipient');
        }
        $mode = $this->mode === '' ? WhatsAppMode::DIRECT : $this->mode;
        if ($mode !== WhatsAppMode::DIRECT && $mode !== WhatsAppMode::BULK) {
            throw new InvalidMessageException("panmail: \"{$this->mode}\" is not a WhatsApp send mode");
        }
        if ($this->sendAt !== null && $mode !== WhatsAppMode::BULK) {
            throw new InvalidMessageException('panmail: only a bulk WhatsApp send can be scheduled');
        }

        $recipients = [];
        foreach ($this->recipients as $r) {
            if ($r->number === '') {
                throw new InvalidMessageException('panmail: every WhatsApp recipient needs a number');
            }
            $wire = ['number' => $r->number];
            if ($r->name !== '') {
                $wire['name'] = $r->name;
            }
            if ($r->values !== []) {
                $wire['values'] = array_values($r->values);
            }
            $recipients[] = $wire;
        }

        $payload = [
            'providerId' => $this->providerId,
            'templateId' => $this->templateId,
            'recipients' => $recipients,
            'mode' => $mode,
            'idempotencyKey' => $this->idempotencyKey,
        ];
        $headerParams = [];
        foreach ($this->headerParams as $p) {
            $headerParams[] = ['key' => $p->key, 'value' => $p->value];
        }
        $buttons = [];
        foreach ($this->buttons as $b) {
            $wire = ['value' => $b->value];
            if ($b->index !== '') {
                $wire['index'] = $b->index;
            }
            if ($b->type !== '') {
                $wire['type'] = $b->type;
            }
            $buttons[] = $wire;
        }
        $optional = [
            'language' => $this->language,
            'name' => $this->name,
            'headerFormat' => $this->headerFormat,
            'headerParams' => $headerParams,
            'buttons' => $buttons,
            'sendAt' => $this->sendAt === null ? ''
                : \DateTimeImmutable::createFromInterface($this->sendAt)
                    ->setTimezone(new \DateTimeZone('UTC'))->format('Y-m-d\TH:i:s\Z'),
            // An object, so an empty map stays {} and never becomes [].
            'metadata' => $this->metadata === [] ? [] : (object) $this->metadata,
        ];
        foreach ($optional as $field => $value) {
            if ($value !== '' && $value !== []) {
                $payload[$field] = $value;
            }
        }

        return $payload;
    }
}
