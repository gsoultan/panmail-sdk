<?php

declare(strict_types=1);

namespace Panmail;

use Panmail\Exception\InvalidMessageException;

/** What a Telegram message says and carries. */
final class TelegramContent
{
    /**
     * @param string                     $text      The message, up to 4096 characters, or a file's caption, up to 1024.
     * @param string                     $type      A TelegramMediaType constant; empty is TEXT.
     * @param string                     $parseMode A TelegramParseMode constant; empty is plain text.
     * @param string                     $mediaUrl  A public https URL Telegram fetches. A file type needs this or $mediaId.
     * @param string                     $mediaId   A file the console uploaded.
     * @param list<list<TelegramButton>> $buttons   Up to 10 rows of up to 8 buttons.
     */
    public function __construct(
        public readonly string $text = '',
        public readonly string $type = '',
        public readonly string $parseMode = '',
        public readonly string $mediaUrl = '',
        public readonly string $mediaId = '',
        public readonly array $buttons = [],
        public readonly bool $silent = false,
        public readonly bool $protectContent = false,
        public readonly bool $disableLinkPreview = false,
    ) {
    }

    /**
     * The content in protobuf JSON, which leaves a zero value out.
     *
     * @return array<string, mixed>
     *
     * @throws InvalidMessageException what the gateway would refuse
     */
    public function toArray(): array
    {
        $type = $this->type === '' || $this->type === TelegramMediaType::UNSPECIFIED ? TelegramMediaType::TEXT : $this->type;
        if (!in_array($type, TelegramMediaType::SENDABLE, true)) {
            throw new InvalidMessageException("panmail: \"{$this->type}\" is not a Telegram media type");
        }
        $parse = $this->parseMode === TelegramParseMode::PLAIN ? '' : $this->parseMode;
        if ($parse !== '' && $parse !== TelegramParseMode::HTML && $parse !== TelegramParseMode::MARKDOWN_V2) {
            throw new InvalidMessageException("panmail: \"{$this->parseMode}\" is not a Telegram parse mode");
        }
        if ($type === TelegramMediaType::TEXT && trim($this->text) === '') {
            throw new InvalidMessageException('panmail: a Telegram text message needs text');
        }
        if ($type !== TelegramMediaType::TEXT && ($this->mediaUrl === '') === ($this->mediaId === '')) {
            throw new InvalidMessageException('panmail: a Telegram file needs a media URL or a media id, not both');
        }

        $rows = [];
        foreach ($this->buttons as $row) {
            $buttons = [];
            foreach ($row as $b) {
                if (($b->url === '') === ($b->callbackData === '')) {
                    throw new InvalidMessageException('panmail: a Telegram button needs a URL or callback data, not both');
                }
                $wire = ['text' => $b->text];
                if ($b->url !== '') {
                    $wire['url'] = $b->url;
                }
                if ($b->callbackData !== '') {
                    $wire['callbackData'] = $b->callbackData;
                }
                $buttons[] = $wire;
            }
            $rows[] = ['buttons' => $buttons];
        }

        $payload = ['type' => $type];
        $optional = [
            'text' => $this->text,
            'parseMode' => $parse,
            'mediaUrl' => $this->mediaUrl,
            'mediaId' => $this->mediaId,
            'buttons' => $rows,
            'silent' => $this->silent,
            'protectContent' => $this->protectContent,
            'disableLinkPreview' => $this->disableLinkPreview,
        ];
        foreach ($optional as $field => $value) {
            if ($value !== '' && $value !== [] && $value !== false) {
                $payload[$field] = $value;
            }
        }

        return $payload;
    }
}
