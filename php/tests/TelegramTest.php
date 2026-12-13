<?php

declare(strict_types=1);

namespace Panmail\Tests;

use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;
use Panmail\Client;
use Panmail\Exception\ApiException;
use Panmail\Exception\IdempotencyKeyConflictException;
use Panmail\Exception\InvalidMessageException;
use Panmail\Exception\PanmailException;
use Panmail\Exception\SuppressedRecipientException;
use Panmail\Exception\TransportException;
use Panmail\ParsedWebhook;
use Panmail\PushProviderHealth;
use Panmail\Telegram;
use Panmail\TelegramButton;
use Panmail\TelegramChatStatus;
use Panmail\TelegramDelivery;
use Panmail\TelegramEvent;
use Panmail\TelegramFailure;
use Panmail\TelegramInbound;
use Panmail\TelegramMedia;
use Panmail\TelegramMediaType;
use Panmail\TelegramOutcome;
use Panmail\TelegramParseMode;
use Panmail\TelegramRecipient;
use Panmail\Transport\Response;
use Panmail\Webhook;

final class TelegramTest extends TestCase
{
    private const BASE = 'https://mail.example.com';
    private const SECRET = 'whsec_test';
    private const BOT = '3f1c2b7a-0000-4000-8000-0000000000f4';

    /** @param array<string, mixed> $options */
    private static function client(FakeTransport $transport, array $options = []): Client
    {
        return new Client(self::BASE, 'test-key', ['transport' => $transport] + $options);
    }

    /** @param array<string, mixed> $body */
    private static function ok(array $body): Response
    {
        return new Response(200, ['content-type' => 'application/json'], json_encode($body, JSON_THROW_ON_ERROR));
    }

    private static function refusal(int $status, string $code, string $message): Response
    {
        return new Response($status, [], json_encode(['code' => $code, 'message' => $message], JSON_THROW_ON_ERROR));
    }

    private static function dropped(): TransportException
    {
        return new TransportException('panmail: the request did not complete: connection reset by peer');
    }

    private static function orderShipped(string $key = 'order-1042/shipped'): Telegram
    {
        return new Telegram(
            botId: self::BOT,
            idempotencyKey: $key,
            recipients: [new TelegramRecipient('123456789', 'Ana')],
            text: 'Your order A-1042 has shipped.',
        );
    }

    /** @return array<string, mixed> */
    private static function queued(string $messageId, bool $duplicate = false): array
    {
        return [
            'message' => [
                'id' => $messageId,
                'botId' => self::BOT,
                'idempotencyKey' => 'order-1042/shipped',
                'content' => ['type' => 'TELEGRAM_MEDIA_TYPE_TEXT', 'text' => 'Your order A-1042 has shipped.'],
                'recipients' => 1,
                'createdAt' => '2026-12-01T10:00:02Z',
                'deliveries' => [[
                    'id' => 'd1',
                    'messageId' => $messageId,
                    'botId' => self::BOT,
                    'chatId' => '123456789',
                    'chatName' => 'Ana',
                    'outcome' => 'TELEGRAM_OUTCOME_QUEUED',
                    'nextAttemptAt' => '2026-12-01T10:00:02Z',
                    'createdAt' => '2026-12-01T10:00:02Z',
                    'updatedAt' => '2026-12-01T10:00:02Z',
                ]],
            ],
            'duplicate' => $duplicate,
        ];
    }

    private static function failedSend(Client $client, Telegram $send): PanmailException
    {
        try {
            $client->sendTelegram($send);
        } catch (PanmailException $e) {
            return $e;
        }
        self::fail('sendTelegram returned without an exception');
    }

    public function testSendTelegram(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        $result = self::client($transport)->sendTelegram(self::orderShipped());

        self::assertSame(self::BASE . '/panmail.v1.TelegramService/SendTelegram', $transport->calls[0]['url']);
        self::assertSame([
            'botId' => self::BOT,
            'recipients' => [['chatId' => '123456789', 'name' => 'Ana']],
            'content' => ['type' => TelegramMediaType::TEXT, 'text' => 'Your order A-1042 has shipped.'],
            'idempotencyKey' => 'order-1042/shipped',
        ], $transport->calls[0]['body']);

        $at = new \DateTimeImmutable('2026-12-01T10:00:02Z');
        self::assertFalse($result->duplicate);
        $m = $result->message;
        self::assertSame('m1', $m->id);
        self::assertSame(TelegramMediaType::TEXT, $m->type);
        self::assertSame(TelegramParseMode::PLAIN, $m->parseMode);
        self::assertSame(1, $m->recipients);
        self::assertEquals([new TelegramDelivery(
            id: 'd1',
            messageId: 'm1',
            botId: self::BOT,
            chatId: '123456789',
            chatName: 'Ana',
            outcome: TelegramOutcome::QUEUED,
            failure: TelegramFailure::UNSPECIFIED,
            attempts: 0,
            nextAttemptAt: $at,
            telegramMessageId: 0,
            httpStatus: 0,
            errorMessage: '',
            sentAt: null,
            createdAt: $at,
            updatedAt: $at,
        )], $m->deliveries);
    }

    public function testSendTelegramCarriesAFileAndButtons(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));
        $send = new Telegram(
            botId: self::BOT,
            idempotencyKey: 'k',
            recipients: [new TelegramRecipient('123456789', 'Ana'), new TelegramRecipient('@acme_news')],
            text: '<b>Invoice</b> A-1042',
            type: TelegramMediaType::DOCUMENT,
            parseMode: TelegramParseMode::HTML,
            mediaId: 'media-1',
            buttons: [[
                new TelegramButton('Track', url: 'https://acme.example/t/1042'),
                new TelegramButton('Help', callbackData: 'help:1042'),
            ]],
            silent: true,
            protectContent: true,
            name: 'Invoices',
            metadata: ['order' => '1042'],
        );

        self::client($transport)->sendTelegram($send);

        $body = $transport->calls[0]['body'];
        self::assertSame([
            'type' => TelegramMediaType::DOCUMENT,
            'text' => '<b>Invoice</b> A-1042',
            'parseMode' => TelegramParseMode::HTML,
            'mediaId' => 'media-1',
            'buttons' => [['buttons' => [
                ['text' => 'Track', 'url' => 'https://acme.example/t/1042'],
                ['text' => 'Help', 'callbackData' => 'help:1042'],
            ]]],
            'silent' => true,
            'protectContent' => true,
        ], $body['content']);
        self::assertSame([['chatId' => '123456789', 'name' => 'Ana'], ['chatId' => '@acme_news']], $body['recipients']);
        self::assertSame('Invoices', $body['name']);
        self::assertSame(['order' => '1042'], $body['metadata']);
    }

    /** @return iterable<string, array{Telegram}> */
    public static function refused(): iterable
    {
        $chat = [new TelegramRecipient('123456789')];
        yield 'no key' => [self::orderShipped('')];
        yield 'a long key' => [self::orderShipped(str_repeat('k', 201))];
        yield "the gateway's key" => [self::orderShipped('auto:1')];
        yield 'no bot' => [new Telegram('', 'k', $chat, 'hi')];
        yield 'no chats' => [new Telegram(self::BOT, 'k', [], 'hi')];
        yield 'no chat id' => [new Telegram(self::BOT, 'k', [new TelegramRecipient('', 'Ana')], 'hi')];
        yield 'an unknown type' => [new Telegram(self::BOT, 'k', $chat, 'hi', type: 'STICKER')];
        yield 'an unknown mode' => [new Telegram(self::BOT, 'k', $chat, 'hi', parseMode: 'MARKDOWN')];
        yield 'no text' => [new Telegram(self::BOT, 'k', $chat)];
        yield 'a text with a file' => [new Telegram(self::BOT, 'k', $chat, 'hi', mediaUrl: 'https://acme.example/a.png')];
        yield 'a file without one' => [new Telegram(self::BOT, 'k', $chat, type: TelegramMediaType::PHOTO)];
        yield 'a file with both' => [new Telegram(
            self::BOT, 'k', $chat, type: TelegramMediaType::PHOTO, mediaId: 'm', mediaUrl: 'https://acme.example/a.png'
        )];
        yield 'a file without a preview' => [new Telegram(
            self::BOT, 'k', $chat, type: TelegramMediaType::PHOTO, mediaId: 'm', disableLinkPreview: true
        )];
        yield 'an empty row' => [new Telegram(self::BOT, 'k', $chat, 'hi', buttons: [[]])];
        yield 'a button with both' => [new Telegram(self::BOT, 'k', $chat, 'hi', buttons: [[new TelegramButton('x', 'https://a', 'x')]])];
        yield 'a button with none' => [new Telegram(self::BOT, 'k', $chat, 'hi', buttons: [[new TelegramButton('x')]])];
    }

    #[DataProvider('refused')]
    public function testSendTelegramRefusesWhatTheGatewayWould(Telegram $send): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        self::assertInstanceOf(InvalidMessageException::class, self::failedSend(self::client($transport), $send));
        self::assertCount(0, $transport->calls);
    }

    public function testSendTelegramReportsADuplicate(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m_first', true)));

        $result = self::client($transport)->sendTelegram(self::orderShipped());

        self::assertTrue($result->duplicate);
        self::assertSame('m_first', $result->message->id);
    }

    public function testSendTelegramRefusesAnAnswerWithoutTheMessage(): void
    {
        $transport = new FakeTransport(self::ok([]));

        self::assertInstanceOf(TransportException::class, self::failedSend(self::client($transport), self::orderShipped()));
    }

    public function testAReusedTelegramKeyIsItsOwnRefusal(): void
    {
        $transport = new FakeTransport(self::refusal(409, 'already_exists', 'idempotency key reused for a different send'));

        self::assertInstanceOf(
            IdempotencyKeyConflictException::class,
            self::failedSend(self::client($transport), self::orderShipped())
        );
    }

    /** failed_precondition on a Telegram send is the bot or its media refusing — never a suppressed recipient. */
    public function testATelegramFailedPreconditionIsNotASuppression(): void
    {
        $transport = new FakeTransport(self::refusal(400, 'failed_precondition', "telegram: the bot's token cannot be read"));

        $e = self::failedSend(self::client($transport), self::orderShipped());

        self::assertNotInstanceOf(SuppressedRecipientException::class, $e);
        self::assertInstanceOf(ApiException::class, $e);
        self::assertSame('failed_precondition', $e->connectCode);
    }

    public function testSendTelegramRetriesAnUnknownOutcomeOnlyWhenAsked(): void
    {
        $transport = new FakeTransport(self::dropped(), self::ok(self::queued('m_first', true)));

        $result = self::client($transport, ['transportRetries' => 1])->sendTelegram(self::orderShipped());

        self::assertSame('m_first', $result->message->id);
        self::assertCount(2, $transport->calls);
        foreach ($transport->calls as $call) {
            self::assertSame('order-1042/shipped', $call['body']['idempotencyKey']);
        }

        $once = new FakeTransport(self::dropped());
        self::assertInstanceOf(TransportException::class, self::failedSend(self::client($once), self::orderShipped()));
        self::assertCount(1, $once->calls);
    }

    public function testSendTelegramDoesNotRetryARefusal(): void
    {
        $transport = new FakeTransport(self::refusal(400, 'invalid_argument', 'a text message is at most 4096 characters'));

        self::failedSend(self::client($transport, ['transportRetries' => 3]), self::orderShipped());

        self::assertCount(1, $transport->calls);
    }

    public function testTelegramMessage(): void
    {
        $body = self::queued('m1');
        $body['message']['deliveries'][0]['outcome'] = 'TELEGRAM_OUTCOME_FAILED';
        $body['message']['deliveries'][0]['failure'] = 'TELEGRAM_FAILURE_BLOCKED';
        $body['message']['deliveries'][0]['telegramMessageId'] = '4211';
        $body['message']['deliveries'][0]['httpStatus'] = 403;
        $transport = new FakeTransport(self::ok($body));

        $m = self::client($transport)->telegramMessage('m1');

        self::assertSame(self::BASE . '/panmail.v1.TelegramService/GetTelegramMessage', $transport->calls[0]['url']);
        self::assertSame(['id' => 'm1'], $transport->calls[0]['body']);
        self::assertSame(TelegramOutcome::FAILED, $m->deliveries[0]->outcome);
        self::assertSame(TelegramFailure::BLOCKED, $m->deliveries[0]->failure);
        self::assertSame(4211, $m->deliveries[0]->telegramMessageId);
        self::assertSame(403, $m->deliveries[0]->httpStatus);
    }

    public function testTelegramMessageNeedsAnId(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        try {
            self::client($transport)->telegramMessage('');
            self::fail('telegramMessage accepted no id');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }

    public function testUploadTelegramMedia(): void
    {
        $transport = new FakeTransport(self::ok(['mediaId' => 'media-1', 'size' => '5']));

        $media = self::client($transport)->uploadTelegramMedia('bot-1', 'a.pdf', 'hello');

        self::assertSame(self::BASE . '/panmail.v1.TelegramService/UploadTelegramMedia', $transport->calls[0]['url']);
        self::assertSame(
            ['botId' => 'bot-1', 'fileName' => 'a.pdf', 'content' => base64_encode('hello')],
            $transport->calls[0]['body']
        );
        self::assertEquals(new TelegramMedia('media-1', 5), $media);
    }

    /** @return iterable<string, array{string, string, string}> */
    public static function refusedUploads(): iterable
    {
        yield 'no bot' => ['', 'a.pdf', 'x'];
        yield 'no name' => ['b', '', 'x'];
        yield 'no content' => ['b', 'a.pdf', ''];
        yield 'a large one' => ['b', 'a.pdf', str_repeat('x', Client::MAX_TELEGRAM_UPLOAD + 1)];
    }

    #[DataProvider('refusedUploads')]
    public function testUploadTelegramMediaRefusesWhatTheGatewayWould(string $bot, string $file, string $content): void
    {
        $transport = new FakeTransport(self::ok(['mediaId' => 'm']));

        try {
            self::client($transport)->uploadTelegramMedia($bot, $file, $content);
            self::fail('uploadTelegramMedia accepted it');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }

    /** An upload whose answer was lost is not asked again: a repeat would store the file twice. */
    public function testUploadTelegramMediaIsNotRetried(): void
    {
        $transport = new FakeTransport(self::dropped(), self::ok(['mediaId' => 'm']));

        try {
            self::client($transport, ['transportRetries' => 3])->uploadTelegramMedia('b', 'a.pdf', 'x');
            self::fail('uploadTelegramMedia succeeded against a gateway that hung up');
        } catch (TransportException) {
        }
        self::assertCount(1, $transport->calls);
    }

    /** One body from testdata/webhook-payloads.json: bytes as the gateway builds them. */
    private static function gatewayBody(string $name): string
    {
        /** @var array{bodies: array<string, string>} $fixture */
        $fixture = json_decode(
            (string) file_get_contents(__DIR__ . '/../../testdata/webhook-payloads.json'),
            true,
            512,
            JSON_THROW_ON_ERROR
        );

        return $fixture['bodies'][$name] ?? self::fail("no $name in the fixture");
    }

    private static function parse(string $body): ParsedWebhook
    {
        $now = time();

        return Webhook::parse(self::SECRET, [
            Webhook::DELIVERY_HEADER => 'delivery-1',
            Webhook::TIMESTAMP_HEADER => (string) $now,
            Webhook::SIGNATURE_HEADER => 'sha256=' . hash_hmac('sha256', $now . '.' . $body, self::SECRET),
        ], $body);
    }

    private static function at(int $seconds): \DateTimeImmutable
    {
        return (new \DateTimeImmutable("@$seconds"))->setTimezone(new \DateTimeZone('UTC'));
    }

    public function testParseWebhookReadsASentTelegram(): void
    {
        self::assertEquals(new TelegramEvent(
            messageId: '0193b2f1-0000-7000-8000-0000000000d1',
            deliveryId: '0193b2f1-0000-7000-8000-0000000000d2',
            botId: self::BOT,
            chatId: '123456789',
            chatName: 'Ana',
            type: 'photo',
            outcome: TelegramOutcome::SENT,
            failure: TelegramFailure::UNSPECIFIED,
            telegramMessageId: 4211,
            attempts: 1,
            errorMessage: '',
            metadata: ['order' => '1042'],
        ), self::parse(self::gatewayBody('telegram_sent'))->payload);
    }

    public function testParseWebhookReadsAFailedTelegram(): void
    {
        $event = self::parse(self::gatewayBody('telegram_failed'))->payload;

        self::assertInstanceOf(TelegramEvent::class, $event);
        self::assertSame(TelegramOutcome::FAILED, $event->outcome);
        self::assertSame(TelegramFailure::BLOCKED, $event->failure);
        self::assertSame('5550001111', $event->chatId);
        self::assertStringContainsString('blocked', $event->errorMessage);
    }

    public function testParseWebhookReadsATelegramMessageReceived(): void
    {
        self::assertEquals(new TelegramInbound(
            botId: self::BOT,
            conversationId: '0193b2f1-0000-7000-8000-0000000000e1',
            messageId: '0193b2f1-0000-7000-8000-0000000000e2',
            chatId: '123456789',
            chatType: 'private',
            chatTitle: 'Ana Wijaya',
            fromId: 123456789,
            fromName: 'Ana Wijaya',
            fromUsername: 'anawijaya',
            type: 'document',
            text: 'The signed form',
            callbackData: '',
            telegramMessageId: 706,
            replyToMessageId: 4211,
            hasFile: true,
            fileName: 'form.pdf',
            mimeType: 'application/pdf',
            edited: false,
            receivedAt: self::at(1764583200),
        ), self::parse(self::gatewayBody('telegram_message_received'))->payload);
    }

    public function testParseWebhookReadsATelegramButtonPress(): void
    {
        $event = self::parse(self::gatewayBody('telegram_callback'))->payload;

        self::assertInstanceOf(TelegramInbound::class, $event);
        self::assertSame('callback', $event->type);
        self::assertSame('track:A-1042', $event->callbackData);
        self::assertSame(4211, $event->telegramMessageId);
        self::assertSame('', $event->text);
    }

    public function testParseWebhookReadsATelegramChatStatus(): void
    {
        self::assertEquals(new TelegramChatStatus(
            botId: self::BOT,
            conversationId: '0193b2f1-0000-7000-8000-0000000000e4',
            chatId: '5550001111',
            chatType: 'private',
            chatTitle: 'Budi',
            oldStatus: 'member',
            newStatus: 'kicked',
            blocked: true,
            byId: 5550001111,
            byName: 'Budi',
            changedAt: self::at(1764583100),
        ), self::parse(self::gatewayBody('telegram_chat_status'))->payload);
    }

    public function testParseWebhookReadsATelegramBotGoingUnhealthy(): void
    {
        $event = self::parse(self::gatewayBody('telegram_bot_unhealthy'))->payload;

        self::assertInstanceOf(PushProviderHealth::class, $event);
        self::assertSame('TELEGRAM', $event->channel);
        self::assertSame('UNHEALTHY', $event->health);
        self::assertSame('Order updates', $event->providerName);
    }

    /** @return iterable<string, array{string, class-string}> */
    public static function telegramFixtures(): iterable
    {
        yield 'outcomes' => ['telegram-outcomes.json', TelegramOutcome::class];
        yield 'failures' => ['telegram-failures.json', TelegramFailure::class];
    }

    /** @param class-string $class */
    #[DataProvider('telegramFixtures')]
    public function testTelegramConstantsMatchTheSharedFixtures(string $file, string $class): void
    {
        $raw = file_get_contents(__DIR__ . '/../../testdata/' . $file);
        self::assertIsString($raw);

        /** @var array{constants: array<string, string>} $fixture */
        $fixture = json_decode($raw, true, 512, JSON_THROW_ON_ERROR);
        $expected = $fixture['constants'];
        $exported = (new \ReflectionClass($class))->getConstants();
        ksort($expected);
        ksort($exported);

        self::assertSame($expected, $exported);
    }
}
