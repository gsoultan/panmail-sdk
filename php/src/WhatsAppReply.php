<?php

declare(strict_types=1);

namespace Panmail;

use Panmail\Exception\InvalidMessageException;

/**
 * A free message into a conversation a customer started. WhatsApp allows it
 * only for 24 hours after the customer's last message:
 * WhatsAppInbound::$replyBefore says until when. After that, send a template.
 */
final class WhatsAppReply
{
    public const TEXT = 'text';
    public const IMAGE = 'image';
    public const DOCUMENT = 'document';
    public const AUDIO = 'audio';
    public const VIDEO = 'video';

    /** WhatsApp's bound on a text message, in characters. */
    private const MAX_TEXT = 4096;

    public function __construct(
        /** WhatsAppInbound::$conversationId. */
        public readonly string $conversationId,

        /** The message, or a media message's caption. */
        public readonly string $text = '',

        /** self::TEXT (the default) or a media type. */
        public readonly string $type = self::TEXT,

        /** For media, a public https URL the provider can fetch. */
        public readonly string $mediaUrl = '',
    ) {
    }

    /**
     * The request as the gateway reads it.
     *
     * @return array<string, string>
     *
     * @throws InvalidMessageException what the gateway would refuse
     */
    public function toArray(): array
    {
        if ($this->conversationId === '') {
            throw new InvalidMessageException('panmail: a WhatsApp reply needs a conversation id');
        }
        $mediaUrl = trim($this->mediaUrl);
        $type = strtolower(trim($this->type));
        if ($type === '') {
            $type = self::TEXT;
        }
        switch ($type) {
            case self::TEXT:
                if (trim($this->text) === '') {
                    throw new InvalidMessageException('panmail: a text reply needs text');
                }
                if ($mediaUrl !== '') {
                    throw new InvalidMessageException('panmail: a text reply takes no media URL');
                }
                break;
            case self::IMAGE:
            case self::DOCUMENT:
            case self::AUDIO:
            case self::VIDEO:
                if (!str_starts_with($mediaUrl, 'https://')) {
                    throw new InvalidMessageException(sprintf('panmail: a %s reply needs a public https media URL', $type));
                }
                break;
            default:
                throw new InvalidMessageException(sprintf('panmail: "%s" is not a WhatsApp reply type', $this->type));
        }
        // Counted with PCRE rather than mbstring, which this package does
        // not require.
        $length = preg_match_all('/./su', $this->text);
        if ($length === false) {
            throw new InvalidMessageException('panmail: a WhatsApp reply must be UTF-8');
        }
        if ($length > self::MAX_TEXT) {
            throw new InvalidMessageException(sprintf(
                'panmail: a WhatsApp reply is %d characters; WhatsApp takes at most %d',
                $length,
                self::MAX_TEXT,
            ));
        }

        $request = ['conversationId' => $this->conversationId, 'type' => $type];
        if ($this->text !== '') {
            $request['text'] = $this->text;
        }
        if ($mediaUrl !== '') {
            $request['mediaUrl'] = $mediaUrl;
        }

        return $request;
    }
}
