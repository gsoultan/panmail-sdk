<?php

declare(strict_types=1);

namespace Panmail;

use Panmail\Exception\InvalidMessageException;

/** One Telegram message to one chat or many. */
final class Telegram
{
    /** The gateway's bound on a Telegram idempotency key, in bytes. */
    private const MAX_IDEMPOTENCY_KEY_LENGTH = 200;

    /** The most chats one send takes. */
    private const MAX_RECIPIENTS = 10_000;

    private const TYPES = [
        TelegramMediaType::TEXT, TelegramMediaType::PHOTO, TelegramMediaType::DOCUMENT, TelegramMediaType::VIDEO,
        TelegramMediaType::AUDIO, TelegramMediaType::VOICE, TelegramMediaType::ANIMATION,
    ];

    /**
     * @param string                       $botId              The bot to send from.
     * @param string                       $idempotencyKey     Required, at most 200 bytes, and not starting with "auto:".
     *                                                         The gateway answers a repeat with the same key and the
     *                                                         same send with the first send's result, and with an
     *                                                         IdempotencyKeyConflictException when the send differs.
     * @param list<TelegramRecipient>      $recipients
     * @param string                       $text               The message, or a file's caption.
     * @param string                       $type               A TelegramMediaType constant; empty is TEXT.
     * @param string                       $parseMode          A TelegramParseMode constant; empty is plain.
     * @param string                       $mediaId            A file from uploadTelegramMedia(). A file send has exactly
     *                                                         one of $mediaId and $mediaUrl.
     * @param string                       $mediaUrl           An https link Telegram fetches itself.
     * @param list<list<TelegramButton>>   $buttons            Rows of inline buttons.
     * @param bool                         $silent             Arrives without a sound.
     * @param bool                         $protectContent     No forwarding or saving.
     * @param bool                         $disableLinkPreview A text send's link preview left out.
     * @param string                       $name               For finding the send later.
     * @param array<string, string>        $metadata           Yours, echoed back in every webhook for this send.
     */
    public function __construct(
        public readonly string $botId,
        public readonly string $idempotencyKey,
        public readonly array $recipients,
        public readonly string $text = '',
        public readonly string $type = '',
        public readonly string $parseMode = '',
        public readonly string $mediaId = '',
        public readonly string $mediaUrl = '',
        public readonly array $buttons = [],
        public readonly bool $silent = false,
        public readonly bool $protectContent = false,
        public readonly bool $disableLinkPreview = false,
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
        if (str_starts_with($this->idempotencyKey, 'auto:')) {
            throw new InvalidMessageException(
                'panmail: a Telegram idempotency key may not start with "auto:"; the gateway keeps those for its own'
            );
        }
        if ($this->botId === '') {
            throw new InvalidMessageException('panmail: a Telegram send needs a bot id');
        }
        if ($this->recipients === []) {
            throw new InvalidMessageException('panmail: a Telegram send needs at least one chat');
        }
        if (count($this->recipients) > self::MAX_RECIPIENTS) {
            throw new InvalidMessageException(
                'panmail: a Telegram send has ' . count($this->recipients)
                . ' chats; the gateway takes at most ' . self::MAX_RECIPIENTS
            );
        }
        $type = $this->type === '' ? TelegramMediaType::TEXT : $this->type;
        if (!in_array($type, self::TYPES, true)) {
            throw new InvalidMessageException("panmail: \"{$this->type}\" is not a Telegram media type");
        }
        $parseMode = $this->parseMode === '' ? TelegramParseMode::PLAIN : $this->parseMode;
        if (!in_array($parseMode, [TelegramParseMode::PLAIN, TelegramParseMode::HTML, TelegramParseMode::MARKDOWN_V2], true)) {
            throw new InvalidMessageException("panmail: \"{$this->parseMode}\" is not a Telegram parse mode");
        }
        if ($type === TelegramMediaType::TEXT) {
            if ($this->text === '') {
                throw new InvalidMessageException('panmail: a Telegram text send needs its text');
            }
            if ($this->mediaId !== '' || $this->mediaUrl !== '') {
                throw new InvalidMessageException('panmail: a Telegram text send carries no file; set a type for one');
            }
        } else {
            if (($this->mediaId === '') === ($this->mediaUrl === '')) {
                throw new InvalidMessageException(
                    'panmail: a Telegram file send needs exactly one of mediaId and mediaUrl'
                );
            }
            if ($this->disableLinkPreview) {
                throw new InvalidMessageException('panmail: disableLinkPreview is for a text send');
            }
        }

        $recipients = [];
        foreach ($this->recipients as $r) {
            if ($r->chatId === '') {
                throw new InvalidMessageException('panmail: every Telegram recipient needs a chat id');
            }
            $wire = ['chatId' => $r->chatId];
            if ($r->name !== '') {
                $wire['name'] = $r->name;
            }
            $recipients[] = $wire;
        }

        $rows = [];
        foreach ($this->buttons as $row) {
            if ($row === []) {
                throw new InvalidMessageException('panmail: a Telegram button row needs at least one button');
            }
            $wire = [];
            foreach ($row as $b) {
                if ($b->text === '' || ($b->url === '') === ($b->callbackData === '')) {
                    throw new InvalidMessageException(
                        'panmail: a Telegram button needs its text and exactly one of url and callbackData'
                    );
                }
                $button = ['text' => $b->text];
                if ($b->url !== '') {
                    $button['url'] = $b->url;
                } else {
                    $button['callbackData'] = $b->callbackData;
                }
                $wire[] = $button;
            }
            $rows[] = ['buttons' => $wire];
        }

        $content = ['type' => $type];
        $optional = [
            'text' => $this->text,
            'parseMode' => $parseMode === TelegramParseMode::PLAIN ? '' : $parseMode,
            'mediaUrl' => $this->mediaUrl,
            'mediaId' => $this->mediaId,
            'buttons' => $rows,
        ];
        foreach ($optional as $field => $value) {
            if ($value !== '' && $value !== []) {
                $content[$field] = $value;
            }
        }
        foreach (['silent' => $this->silent, 'protectContent' => $this->protectContent,
            'disableLinkPreview' => $this->disableLinkPreview] as $field => $on) {
            if ($on) {
                $content[$field] = true;
            }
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
            // An object, so it never becomes [].
            $payload['metadata'] = (object) $this->metadata;
        }

        return $payload;
    }
}
