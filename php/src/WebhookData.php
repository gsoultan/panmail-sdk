<?php

declare(strict_types=1);

namespace Panmail;

/**
 * Decodes a webhook's data into its typed payload, as strictly as Go's
 * encoding/json does in the Go client: a field may be absent or null, but one
 * that is present must be the type the gateway writes. A payload half decoded
 * would hand back zero values nobody can tell from real ones.
 *
 * The field names are the gateway's Go struct tags, not its protos: it
 * marshals webhook payloads with encoding/json. Hence snake_case, and a
 * delivery event's type as a number.
 *
 * @internal
 */
final class WebhookData
{
    /**
     * EmailEventType by number, checked against the "numbers" of
     * testdata/event-types.json.
     */
    private const STATUS_NUMBERS = [
        0 => Status::UNSPECIFIED,
        1 => Status::SENT,
        2 => Status::DELIVERED,
        3 => Status::OPENED,
        4 => Status::CLICKED,
        5 => Status::BOUNCED,
        6 => Status::HARD_BOUNCE,
        7 => Status::SOFT_BOUNCE,
        8 => Status::SPAM_REPORT,
        9 => Status::UNSUBSCRIBED,
        10 => Status::DROPPED,
        11 => Status::REJECTED,
        12 => Status::PENDING,
        13 => Status::DEFERRED,
        14 => Status::COMPLAINED,
    ];

    /** @throws \UnexpectedValueException */
    public static function mailEvent(mixed $data): MailEvent
    {
        $d = self::object($data, 'the data');

        return new MailEvent(
            id: self::string($d, 'id'),
            messageId: self::string($d, 'message_id'),
            providerId: self::string($d, 'provider_id'),
            providerName: self::string($d, 'provider_name'),
            type: self::status($d['type'] ?? null),
            recipient: self::string($d, 'recipient'),
            subject: self::string($d, 'subject'),
            timestamp: self::time($d, 'timestamp'),
            reason: self::string($d, 'error_message'),
            metadata: ($d['metadata'] ?? null) === null ? [] : self::object($d['metadata'], 'metadata'),
        );
    }

    /** @throws \UnexpectedValueException */
    public static function mailHeld(mixed $data): MailHeld
    {
        $d = self::object($data, 'the data');

        $matched = [];
        foreach (self::list($d, 'matched') as $i => $item) {
            if ($item === null) {
                // Go decodes a null element to a zero value, not an error.
                $item = [];
            }
            $m = self::object($item, "matched[$i]");
            $matched[] = new MatchedCondition(
                field: self::string($m, 'field'),
                operator: self::string($m, 'operator'),
                values: self::strings($m, 'values'),
                header: self::string($m, 'header'),
                number: self::int($m, 'number'),
            );
        }

        return new MailHeld(
            reviewId: self::string($d, 'id'),
            direction: self::string($d, 'direction'),
            messageId: self::string($d, 'message_id'),
            ruleId: self::string($d, 'rule_id'),
            ruleName: self::string($d, 'rule_name'),
            from: self::string($d, 'from'),
            recipients: self::strings($d, 'recipients'),
            subject: self::string($d, 'subject'),
            sizeBytes: self::int($d, 'size_bytes'),
            attachmentCount: self::int($d, 'attachment_count'),
            attachmentNames: self::strings($d, 'attachment_names'),
            matched: $matched,
            heldAt: self::time($d, 'held_at'),
            expiresAt: self::time($d, 'expires_at'),
        );
    }

    /** @throws \UnexpectedValueException */
    public static function mailHoldOutcome(mixed $data): MailHoldOutcome
    {
        $d = self::object($data, 'the data');

        return new MailHoldOutcome(
            reviewId: self::string($d, 'id'),
            direction: self::string($d, 'direction'),
            messageId: self::string($d, 'message_id'),
            ruleId: self::string($d, 'rule_id'),
            ruleName: self::string($d, 'rule_name'),
            from: self::string($d, 'from'),
            recipients: self::strings($d, 'recipients'),
            subject: self::string($d, 'subject'),
            heldAt: self::time($d, 'held_at'),
            decidedAt: self::time($d, 'decided_at'),
            reviewedBy: self::string($d, 'reviewed_by'),
            note: self::string($d, 'note'),
        );
    }

    /** @throws \UnexpectedValueException */
    public static function inboundMail(mixed $data): InboundMail
    {
        $d = self::object($data, 'the data');

        $headers = [];
        $raw = $d['headers'] ?? null;
        if ($raw !== null) {
            foreach (self::object($raw, 'headers') as $name => $value) {
                if ($value !== null && !is_string($value)) {
                    throw new \UnexpectedValueException("header $name is not a string");
                }
                $headers[(string) $name] = (string) $value;
            }
        }

        return new InboundMail(
            id: self::string($d, 'id'),
            from: self::string($d, 'from'),
            to: self::strings($d, 'to'),
            subject: self::string($d, 'subject'),
            html: self::string($d, 'body_html'),
            text: self::string($d, 'body_text'),
            timestamp: self::protoTimestamp($d['timestamp'] ?? null),
            headers: $headers,
        );
    }

    /** @throws \UnexpectedValueException */
    public static function pushEvent(mixed $data): PushEvent
    {
        $d = self::object($data, 'the data');

        $metadata = [];
        $raw = $d['metadata'] ?? null;
        if ($raw !== null) {
            foreach (self::object($raw, 'metadata') as $key => $value) {
                if ($value !== null && !is_string($value)) {
                    throw new \UnexpectedValueException("metadata $key is not a string");
                }
                $metadata[(string) $key] = (string) $value;
            }
        }
        $skipped = $d['skipped_known_invalid'] ?? null;
        if ($skipped !== null && !is_bool($skipped)) {
            throw new \UnexpectedValueException('skipped_known_invalid is not a boolean');
        }

        return new PushEvent(
            messageId: self::string($d, 'message_id'),
            deliveryId: self::string($d, 'delivery_id'),
            providerId: self::string($d, 'provider_id'),
            recipientId: self::string($d, 'recipient_id'),
            token: self::string($d, 'token'),
            topic: self::string($d, 'topic'),
            condition: self::string($d, 'condition'),
            targetDisplay: self::string($d, 'target_display'),
            platform: self::fullEnumName('PUSH_PLATFORM_', self::string($d, 'platform')),
            outcome: self::fullEnumName('PUSH_OUTCOME_', self::string($d, 'outcome')),
            attempts: self::int($d, 'attempts'),
            errorCode: self::string($d, 'error_code'),
            errorMessage: self::string($d, 'error_message'),
            blame: self::string($d, 'blame'),
            fcmMessageId: self::string($d, 'fcm_message_id'),
            nextAttemptAt: self::unix($d, 'next_attempt_at'),
            skippedKnownInvalid: $skipped === true,
            metadata: $metadata,
        );
    }

    /** @throws \UnexpectedValueException */
    public static function pushProviderHealth(mixed $data): PushProviderHealth
    {
        $d = self::object($data, 'the data');

        return new PushProviderHealth(
            providerId: self::string($d, 'provider_id'),
            providerName: self::string($d, 'provider_name'),
            channel: self::string($d, 'channel'),
            health: self::string($d, 'health'),
            since: self::unix($d, 'since'),
            reason: self::string($d, 'reason'),
        );
    }

    /** @throws \UnexpectedValueException */
    public static function whatsAppEvent(mixed $data): WhatsAppEvent
    {
        $d = self::object($data, 'the data');

        $metadata = [];
        $raw = $d['metadata'] ?? null;
        if ($raw !== null) {
            foreach (self::object($raw, 'metadata') as $key => $value) {
                if ($value !== null && !is_string($value)) {
                    throw new \UnexpectedValueException("metadata $key is not a string");
                }
                $metadata[(string) $key] = (string) $value;
            }
        }

        return new WhatsAppEvent(
            messageId: self::string($d, 'message_id'),
            deliveryId: self::string($d, 'delivery_id'),
            providerId: self::string($d, 'provider_id'),
            mode: self::fullEnumName('WHATS_APP_SEND_MODE_', self::string($d, 'mode')),
            templateName: self::string($d, 'template_name'),
            toNumber: self::string($d, 'to_number'),
            toName: self::string($d, 'to_name'),
            recipients: self::int($d, 'recipients'),
            outcome: self::fullEnumName('WHATS_APP_OUTCOME_', self::string($d, 'outcome')),
            status: self::fullEnumName('WHATS_APP_STATUS_', self::string($d, 'status')),
            broadcastId: self::string($d, 'broadcast_id'),
            whatsappMessageId: self::string($d, 'whatsapp_message_id'),
            attempts: self::int($d, 'attempts'),
            errorMessage: self::string($d, 'error_message'),
            metadata: $metadata,
        );
    }

    /** @throws \UnexpectedValueException */
    public static function telegramEvent(mixed $data): TelegramEvent
    {
        $d = self::object($data, 'the data');

        $metadata = [];
        $raw = $d['metadata'] ?? null;
        if ($raw !== null) {
            foreach (self::object($raw, 'metadata') as $key => $value) {
                if ($value !== null && !is_string($value)) {
                    throw new \UnexpectedValueException("metadata $key is not a string");
                }
                $metadata[(string) $key] = (string) $value;
            }
        }

        return new TelegramEvent(
            messageId: self::string($d, 'message_id'),
            deliveryId: self::string($d, 'delivery_id'),
            botId: self::string($d, 'bot_id'),
            chatId: self::string($d, 'chat_id'),
            chatName: self::string($d, 'chat_name'),
            type: self::string($d, 'type'),
            outcome: self::fullEnumName('TELEGRAM_OUTCOME_', self::string($d, 'outcome')),
            failure: self::fullEnumName('TELEGRAM_FAILURE_', self::string($d, 'failure')),
            telegramMessageId: self::int($d, 'telegram_message_id'),
            attempts: self::int($d, 'attempts'),
            errorMessage: self::string($d, 'error_message'),
            metadata: $metadata,
        );
    }

    /** @throws \UnexpectedValueException */
    public static function telegramInbound(mixed $data): TelegramInbound
    {
        $d = self::object($data, 'the data');

        return new TelegramInbound(
            botId: self::string($d, 'bot_id'),
            conversationId: self::string($d, 'conversation_id'),
            messageId: self::string($d, 'message_id'),
            chatId: self::string($d, 'chat_id'),
            chatType: self::string($d, 'chat_type'),
            chatTitle: self::string($d, 'chat_title'),
            fromId: self::int($d, 'from_id'),
            fromName: self::string($d, 'from_name'),
            fromUsername: self::string($d, 'from_username'),
            type: self::string($d, 'type'),
            text: self::string($d, 'text'),
            callbackData: self::string($d, 'callback_data'),
            telegramMessageId: self::int($d, 'telegram_message_id'),
            replyToMessageId: self::int($d, 'reply_to_message_id'),
            hasFile: self::bool($d, 'has_file'),
            fileName: self::string($d, 'file_name'),
            mimeType: self::string($d, 'mime_type'),
            edited: self::bool($d, 'edited'),
            receivedAt: self::unix($d, 'received_at'),
        );
    }

    /** @throws \UnexpectedValueException */
    public static function telegramChatStatus(mixed $data): TelegramChatStatus
    {
        $d = self::object($data, 'the data');

        return new TelegramChatStatus(
            botId: self::string($d, 'bot_id'),
            conversationId: self::string($d, 'conversation_id'),
            chatId: self::string($d, 'chat_id'),
            chatType: self::string($d, 'chat_type'),
            chatTitle: self::string($d, 'chat_title'),
            oldStatus: self::string($d, 'old_status'),
            newStatus: self::string($d, 'new_status'),
            blocked: self::bool($d, 'blocked'),
            byId: self::int($d, 'by_id'),
            byName: self::string($d, 'by_name'),
            changedAt: self::unix($d, 'changed_at'),
        );
    }

    /** @throws \UnexpectedValueException */
    public static function whatsAppInbound(mixed $data): WhatsAppInbound
    {
        $d = self::object($data, 'the data');

        return new WhatsAppInbound(
            providerId: self::string($d, 'provider_id'),
            conversationId: self::string($d, 'conversation_id'),
            messageId: self::string($d, 'message_id'),
            roomId: self::string($d, 'room_id'),
            from: self::string($d, 'from'),
            name: self::string($d, 'name'),
            type: self::string($d, 'type'),
            text: self::string($d, 'text'),
            mediaUrl: self::string($d, 'media_url'),
            replyBefore: self::unix($d, 'reply_before'),
            receivedAt: self::unix($d, 'received_at'),
        );
    }

    /** @throws \UnexpectedValueException */
    public static function whatsAppTemplateStatus(mixed $data): WhatsAppTemplateStatus
    {
        $d = self::object($data, 'the data');

        return new WhatsAppTemplateStatus(
            providerId: self::string($d, 'provider_id'),
            templateId: self::string($d, 'template_id'),
            name: self::string($d, 'name'),
            language: self::string($d, 'language'),
            category: self::string($d, 'category'),
            status: self::string($d, 'status'),
        );
    }

    /**
     * A push webhook's short enum spelling (ACCEPTED) as the enum's name
     * (PUSH_OUTCOME_ACCEPTED). The gateway leaves a platform out when there is
     * none, which is the enum's zero value; a value already in full is taken
     * as it is.
     */
    private static function fullEnumName(string $prefix, string $short): string
    {
        if ($short === '') {
            return $prefix . 'UNSPECIFIED';
        }

        return str_starts_with($short, $prefix) ? $short : $prefix . $short;
    }

    /**
     * Unix seconds, with an absent zero as no time rather than 1970.
     *
     * @param array<mixed> $d
     */
    private static function unix(array $d, string $key): ?\DateTimeImmutable
    {
        $seconds = self::int($d, $key);
        if ($seconds === 0) {
            return null;
        }

        return (new \DateTimeImmutable('@' . $seconds))->setTimezone(new \DateTimeZone('UTC'));
    }

    /**
     * A JSON object. An empty one decodes to an empty PHP array, which is
     * indistinguishable from [] and so accepted as one.
     *
     * @return array<mixed>
     */
    private static function object(mixed $value, string $what): array
    {
        if ($value === null) {
            throw new \UnexpectedValueException("there is no $what");
        }
        if (!is_array($value) || ($value !== [] && array_is_list($value))) {
            throw new \UnexpectedValueException("$what is not an object");
        }

        return $value;
    }

    /** @param array<mixed> $d */
    private static function string(array $d, string $key): string
    {
        $value = $d[$key] ?? null;
        if ($value !== null && !is_string($value)) {
            throw new \UnexpectedValueException("$key is not a string");
        }

        return (string) $value;
    }

    /** @param array<mixed> $d */
    private static function bool(array $d, string $key): bool
    {
        $value = $d[$key] ?? null;
        if ($value !== null && !is_bool($value)) {
            throw new \UnexpectedValueException("$key is not true or false");
        }

        return $value === true;
    }

    /**
     * @param array<mixed> $d
     *
     * @throws \UnexpectedValueException
     */
    private static function int(array $d, string $key): int
    {
        $value = $d[$key] ?? null;
        if ($value !== null && !is_int($value)) {
            throw new \UnexpectedValueException("$key is not a whole number");
        }

        return (int) $value;
    }

    /**
     * @param array<mixed> $d
     *
     * @return array<mixed>
     */
    private static function list(array $d, string $key): array
    {
        $value = $d[$key] ?? null;
        if ($value === null) {
            return [];
        }
        if (!is_array($value) || !array_is_list($value)) {
            throw new \UnexpectedValueException("$key is not a list");
        }

        return $value;
    }

    /**
     * @param array<mixed> $d
     *
     * @return list<string>
     */
    private static function strings(array $d, string $key): array
    {
        $out = [];
        foreach (self::list($d, $key) as $i => $value) {
            if ($value !== null && !is_string($value)) {
                throw new \UnexpectedValueException("{$key}[$i] is not a string");
            }
            $out[] = (string) $value;
        }

        return $out;
    }

    /** @param array<mixed> $d */
    private static function time(array $d, string $key): ?\DateTimeImmutable
    {
        $value = $d[$key] ?? null;
        if ($value === null) {
            return null;
        }
        $parsed = is_string($value) ? Rfc3339::parse($value) : null;
        if ($parsed === null) {
            throw new \UnexpectedValueException("$key is not an RFC 3339 time");
        }

        return $parsed;
    }

    /**
     * A google.protobuf.Timestamp as encoding/json writes the generated
     * struct — {"seconds": n, "nanos": n}, either left out when zero — or as
     * protojson writes it, an RFC 3339 string.
     */
    private static function protoTimestamp(mixed $value): ?\DateTimeImmutable
    {
        if ($value === null) {
            return null;
        }
        if (is_string($value)) {
            return Rfc3339::parse($value)
                ?? throw new \UnexpectedValueException('timestamp is not an RFC 3339 time');
        }
        $parts = self::object($value, 'timestamp');
        $seconds = self::int($parts, 'seconds');
        $nanos = self::int($parts, 'nanos');
        if ($nanos < 0 || $nanos > 999_999_999) {
            throw new \UnexpectedValueException("timestamp's nanos must be 0 to 999999999, not $nanos");
        }
        $micros = intdiv($nanos, 1000);
        $time = \DateTimeImmutable::createFromFormat('U.u', sprintf('%d.%06d', $seconds, $micros));
        if ($time === false) {
            throw new \UnexpectedValueException('timestamp is out of range');
        }

        return $time;
    }

    /**
     * A delivery event's type: the gateway sends the EmailEventType number,
     * because encoding/json knows nothing of enum names. A name is taken as it
     * is, in case that ever changes.
     */
    private static function status(mixed $value): string
    {
        if ($value === null || $value === '') {
            return Status::UNSPECIFIED;
        }
        if (is_int($value)) {
            return self::STATUS_NUMBERS[$value] ?? (string) $value;
        }
        if (is_string($value) || is_float($value)) {
            return (string) $value;
        }
        throw new \UnexpectedValueException('type is not a name or a number');
    }
}
