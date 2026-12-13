<?php

declare(strict_types=1);

namespace Panmail;

use Panmail\Exception\InvalidMessageException;

/** One Telegram message sent through a bot to one chat or many. */
final class Telegram
{
    /** The gateway's bound on a Telegram idempotency key, in bytes. */
    private const MAX_IDEMPOTENCY_KEY_LENGTH = 200;

    /** The prefix of the keys the gateway makes up; it refuses a caller's key that starts with it. */
    private const RESERVED_KEY_PREFIX = 'auto:';

    /**
     * @param string                  $botId          The gateway's bot to send through.
     * @param string                  $idempotencyKey Required, at most 200 bytes, not starting with "auto:". The gateway
     *                                                answers a repeat with the same key and the same send with the first
     *                                                send's result, and with an IdempotencyKeyConflictException when the
     *                                                send differs. The gateway would make one up; this client refuses
     *                                                instead, so that a repeat after an unknown outcome is never a second
     *                                                post in the chat.
     * @param list<TelegramRecipient> $recipients
     * @param string                  $name           For finding the send later.
     * @param array<string, string>   $metadata       Yours, echoed back in every webhook for this send.
     */
    public function __construct(
        public readonly string $botId,
        public readonly string $idempotencyKey,
        public readonly array $recipients,
        public readonly TelegramContent $content,
        public readonly string $name = '',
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
            throw new InvalidMessageException('panmail: a Telegram send needs an idempotency key');
        }
        if (strlen($this->idempotencyKey) > self::MAX_IDEMPOTENCY_KEY_LENGTH) {
            throw new InvalidMessageException(
                'panmail: a Telegram idempotency key is ' . strlen($this->idempotencyKey)
                . ' bytes; the gateway takes at most ' . self::MAX_IDEMPOTENCY_KEY_LENGTH
            );
        }
        if (str_starts_with($this->idempotencyKey, self::RESERVED_KEY_PREFIX)) {
            throw new InvalidMessageException('panmail: a Telegram idempotency key cannot start with "auto:"');
        }
        if ($this->botId === '') {
            throw new InvalidMessageException('panmail: a Telegram send needs a bot id');
        }
        if ($this->recipients === []) {
            throw new InvalidMessageException('panmail: a Telegram send needs at least one recipient');
        }
        $content = $this->content->toArray();

        $recipients = [];
        foreach ($this->recipients as $r) {
            if (trim($r->chatId) === '') {
                throw new InvalidMessageException('panmail: every Telegram recipient needs a chat id');
            }
            $wire = ['chatId' => $r->chatId];
            if ($r->name !== '') {
                $wire['name'] = $r->name;
            }
            $recipients[] = $wire;
        }

        $payload = [
            'botId' => $this->botId,
            'recipients' => $recipients,
            'content' => $content,
            'idempotencyKey' => $this->idempotencyKey,
        ];
        if ($this->name !== '') {
            $payload['name'] = $this->name;
        }
        if ($this->metadata !== []) {
            // An object, so the map stays {} in JSON and never becomes [].
            $payload['metadata'] = (object) $this->metadata;
        }

        return $payload;
    }
}
