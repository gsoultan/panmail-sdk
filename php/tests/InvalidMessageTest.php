<?php

declare(strict_types=1);

namespace Panmail\Tests;

use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;
use Panmail\Client;
use Panmail\Exception\InvalidMessageException;
use Panmail\Message;
use Panmail\Push;
use Panmail\PushDevice;
use Panmail\PushPlatform;
use Panmail\Telegram;
use Panmail\TelegramMediaType;
use Panmail\TelegramRecipient;
use Panmail\Transport\Response;
use Panmail\WhatsApp;
use Panmail\WhatsAppRecipient;
use Panmail\WhatsAppReply;

/**
 * The Go client's TestRefusedBeforeSendingIsAnInvalidMessageError: every send
 * this client refuses locally is an InvalidMessageException, and nothing is
 * sent. Go gained *InvalidMessageError for the same cases; PHP always had it.
 */
final class InvalidMessageTest extends TestCase
{
    private const PROVIDER = '3f1c2b7a-0000-4000-8000-000000000001';

    /** @return iterable<string, array{callable(Client): mixed}> */
    public static function refusedBeforeSending(): iterable
    {
        $push = new Push(
            providerId: self::PROVIDER,
            idempotencyKey: '',
            devices: [new PushDevice('fcm-token-1', PushPlatform::ANDROID)],
            title: 'Your order shipped',
            body: 'It arrives Thursday.',
        );
        $chat = [new TelegramRecipient('123456789')];

        yield 'a message without a recipient' => [static fn (Client $c) => $c->send(new Message(
            providerId: self::PROVIDER, from: 'app@example.com', to: [], subject: 'Hello', text: 'hi',
        ))];
        yield 'a push without a key' => [static fn (Client $c) => $c->sendPush($push)];
        yield 'a push checked without a key' => [static fn (Client $c) => $c->validatePush($push)];
        yield 'a Telegram text without text' => [static fn (Client $c) => $c->sendTelegram(
            new Telegram('3f1c2b7a-0000-4000-8000-0000000000f4', 'k', $chat),
        )];
        yield 'a Telegram photo without a preview to turn off' => [static fn (Client $c) => $c->sendTelegram(new Telegram(
            '3f1c2b7a-0000-4000-8000-0000000000f4', 'k', $chat,
            type: TelegramMediaType::PHOTO, mediaId: 'm', disableLinkPreview: true,
        ))];
        yield 'a WhatsApp send without a template' => [static fn (Client $c) => $c->sendWhatsApp(new WhatsApp(
            providerId: self::PROVIDER, templateId: '', idempotencyKey: 'k',
            recipients: [new WhatsAppRecipient('6281234567890')],
        ))];
        yield 'a WhatsApp reply without a conversation' => [
            static fn (Client $c) => $c->replyWhatsApp(new WhatsAppReply('', 'hi')),
        ];
    }

    /** @param callable(Client): mixed $send */
    #[DataProvider('refusedBeforeSending')]
    public function testRefusedBeforeSendingIsAnInvalidMessageError(callable $send): void
    {
        $transport = new FakeTransport(new Response(200, ['content-type' => 'application/json'], '{}'));
        $client = new Client('https://mail.example.com', 'test-key', ['transport' => $transport]);

        try {
            $send($client);
            self::fail('the send was accepted');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }
}
