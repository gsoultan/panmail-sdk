<?php

declare(strict_types=1);

namespace Panmail;

use Panmail\Exception\InvalidMessageException;

/**
 * One push notification to send. Its target is exactly one of $devices,
 * $topic and $condition.
 */
final class Push
{
    /**
     * The gateway's bound on a push idempotency key, in bytes. It is not the
     * mail send's: the push tables keep the key in an indexed column of their
     * own.
     */
    private const MAX_IDEMPOTENCY_KEY_LENGTH = 200;

    /**
     * @param string                $providerId     The push provider to send through.
     * @param string                $idempotencyKey Required, at most 200 bytes. The gateway answers a
     *                                              repeat with the same key and the same push with the
     *                                              first send's result, and with an
     *                                              IdempotencyKeyConflictException when the push differs.
     * @param list<PushDevice>      $devices
     * @param string                $recipientId    Yours — a user id — and comes back in every webhook.
     * @param string                $imageUrl       A picture FCM fetches and shows with the notification.
     * @param string                $sound          "default", or one the app bundles.
     * @param array<string, string> $data           String data for the app. It may not use the key
     *                                              "attachments" when $attachments is set.
     * @param list<PushAttachment>  $attachments
     * @param int                   $ttlSeconds     How long FCM keeps trying; 0 takes the provider's.
     * @param string                $androidPriority "normal" or "high"; empty takes the provider's.
     * @param array<string, string> $metadata       Yours, echoed back in every webhook for this push.
     */
    public function __construct(
        public readonly string $providerId,
        public readonly string $idempotencyKey,
        public readonly array $devices = [],
        public readonly string $topic = '',
        public readonly string $condition = '',
        public readonly string $title = '',
        public readonly string $body = '',
        public readonly string $recipientId = '',
        public readonly string $imageUrl = '',
        public readonly string $sound = '',
        public readonly string $androidChannelId = '',
        public readonly array $data = [],
        public readonly array $attachments = [],
        public readonly string $collapseKey = '',
        public readonly int $ttlSeconds = 0,
        public readonly string $androidPriority = '',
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
            throw new InvalidMessageException('panmail: a push needs an idempotency key');
        }
        if (strlen($this->idempotencyKey) > self::MAX_IDEMPOTENCY_KEY_LENGTH) {
            throw new InvalidMessageException(
                'panmail: a push idempotency key is ' . strlen($this->idempotencyKey)
                . ' bytes; the gateway takes at most ' . self::MAX_IDEMPOTENCY_KEY_LENGTH
            );
        }
        if ($this->providerId === '') {
            throw new InvalidMessageException('panmail: a push needs a provider id');
        }
        $targets = (int) ($this->devices !== []) + (int) ($this->topic !== '') + (int) ($this->condition !== '');
        if ($targets !== 1) {
            throw new InvalidMessageException('panmail: a push needs exactly one of devices, a topic or a condition');
        }
        if ($this->ttlSeconds < 0) {
            throw new InvalidMessageException('panmail: a push ttl cannot be negative');
        }

        $payload = [
            'providerId' => $this->providerId,
            'idempotencyKey' => $this->idempotencyKey,
        ];
        $devices = [];
        foreach ($this->devices as $device) {
            if ($device->token === '') {
                throw new InvalidMessageException('panmail: every push device needs a token');
            }
            $wire = ['token' => $device->token];
            if ($device->platform !== '' && $device->platform !== PushPlatform::UNSPECIFIED) {
                $wire['platform'] = $device->platform;
            }
            $devices[] = $wire;
        }
        $attachments = [];
        foreach ($this->attachments as $attachment) {
            if (!str_starts_with($attachment->url, 'https://')) {
                throw new InvalidMessageException('panmail: every push attachment needs an https url');
            }
            $wire = ['url' => $attachment->url];
            if ($attachment->name !== '') {
                $wire['name'] = $attachment->name;
            }
            if ($attachment->mimeType !== '') {
                $wire['mimeType'] = $attachment->mimeType;
            }
            if ($attachment->sizeBytes !== 0) {
                // An int64, which protobuf JSON writes as a string so no
                // reader loses precision.
                $wire['sizeBytes'] = (string) $attachment->sizeBytes;
            }
            $attachments[] = $wire;
        }

        $optional = [
            'recipientId' => $this->recipientId,
            'devices' => $devices,
            'topic' => $this->topic,
            'condition' => $this->condition,
            'title' => $this->title,
            'body' => $this->body,
            'imageUrl' => $this->imageUrl,
            'sound' => $this->sound,
            'androidChannelId' => $this->androidChannelId,
            // Objects, so an empty map stays {} and never becomes [].
            'data' => $this->data === [] ? [] : (object) $this->data,
            'attachments' => $attachments,
            'collapseKey' => $this->collapseKey,
            'ttlSeconds' => $this->ttlSeconds,
            'androidPriority' => $this->androidPriority,
            'metadata' => $this->metadata === [] ? [] : (object) $this->metadata,
        ];
        foreach ($optional as $field => $value) {
            if ($value !== '' && $value !== [] && $value !== 0) {
                $payload[$field] = $value;
            }
        }

        return $payload;
    }
}
