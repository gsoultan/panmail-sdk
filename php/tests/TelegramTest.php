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
use Panmail\Telegram;
use Panmail\TelegramButton;
use Panmail\TelegramContent;
use Panmail\TelegramDelivery;
use Panmail\TelegramFailure;
use Panmail\TelegramMediaType;
use Panmail\TelegramOutcome;
use Panmail\TelegramParseMode;
use Panmail\TelegramRecipient;
use Panmail\Transport\Response;

final class TelegramTest extends TestCase
{
    private const BASE = 'https://mail.example.com';
    private const BOT = '0193b2f1-0000-7000-8000-0000000000b1';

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

    private static function orderShipped(
        string $key = 'order-1042/shipped',
        ?TelegramContent $content = null,
        string $botId = self::BOT,
        ?array $recipients = null,
    ): Telegram {
        return new Telegram(
            botId: $botId,
            idempotencyKey: $key,
            recipients: $recipients ?? [new TelegramRecipient('123456789', 'Ana')],
            content: $content ?? new TelegramContent('Order 1042 has shipped.'),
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
                'content' => ['type' => 'TELEGRAM_MEDIA_TYPE_TEXT', 'text' => 'Order 1042 has shipped.'],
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
        $body = $transport->calls[0]['body'];
        self::assertSame('order-1042/shipped', $body['idempotencyKey']);
        self::assertSame(self::BOT, $body['botId']);
        self::assertSame([['chatId' => '123456789', 'name' => 'Ana']], $body['recipients']);
        // An empty type is sent as TEXT, and plain text carries no parse mode.
        self::assertSame(['type' => TelegramMediaType::TEXT, 'text' => 'Order 1042 has shipped.'], $body['content']);

        $at = new \DateTimeImmutable('2026-12-01T10:00:02Z');
        self::assertFalse($result->duplicate);
        $m = $result->message;
        self::assertSame('m1', $m->id);
        self::assertSame(1, $m->recipients);
        self::assertEquals(
            new TelegramContent('Order 1042 has shipped.', TelegramMediaType::TEXT, TelegramParseMode::PLAIN),
            $m->content
        );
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
            recipients: [new TelegramRecipient('123456789')],
            content: new TelegramContent(
                text: '<b>Shipped</b>',
                type: TelegramMediaType::PHOTO,
                parseMode: TelegramParseMode::HTML,
                mediaUrl: 'https://cdn.example.com/parcel.jpg',
                buttons: [[
                    new TelegramButton('Track', url: 'https://example.com/t/1042'),
                    new TelegramButton('Got it', callbackData: 'ack:1042'),
                ]],
                silent: true,
                protectContent: true,
            ),
            name: 'Shipping notices',
            metadata: ['order' => '1042'],
        );

        self::client($transport)->sendTelegram($send);

        $body = $transport->calls[0]['body'];
        self::assertSame('Shipping notices', $body['name']);
        self::assertSame(['order' => '1042'], $body['metadata']);
        self::assertSame([['chatId' => '123456789']], $body['recipients']);
        self::assertSame([
            'type' => TelegramMediaType::PHOTO,
            'text' => '<b>Shipped</b>',
            'parseMode' => TelegramParseMode::HTML,
            'mediaUrl' => 'https://cdn.example.com/parcel.jpg',
            'buttons' => [['buttons' => [
                ['text' => 'Track', 'url' => 'https://example.com/t/1042'],
                ['text' => 'Got it', 'callbackData' => 'ack:1042'],
            ]]],
            'silent' => true,
            'protectContent' => true,
        ], $body['content']);
    }

    /** @return iterable<string, array{Telegram}> */
    public static function refused(): iterable
    {
        yield 'no key' => [self::orderShipped('')];
        yield 'a long key' => [self::orderShipped(str_repeat('k', 201))];
        yield 'a reserved key' => [self::orderShipped('auto:1')];
        yield 'no bot' => [self::orderShipped(botId: '')];
        yield 'no recipients' => [self::orderShipped(recipients: [])];
        yield 'no chat' => [self::orderShipped(recipients: [new TelegramRecipient('', 'Ana')])];
        yield 'no text' => [self::orderShipped(content: new TelegramContent(' '))];
        yield 'an unknown type' => [self::orderShipped(content: new TelegramContent('x', 'PHOTO'))];
        yield 'an unknown parse' => [self::orderShipped(content: new TelegramContent('x', parseMode: 'HTML'))];
        yield 'a file without it' => [self::orderShipped(content: new TelegramContent(type: TelegramMediaType::DOCUMENT))];
        yield 'a file twice' => [self::orderShipped(content: new TelegramContent(
            type: TelegramMediaType::DOCUMENT,
            mediaUrl: 'https://x.example/a.pdf',
            mediaId: 'f1',
        ))];
        yield 'a button with both' => [self::orderShipped(content: new TelegramContent(
            'x',
            buttons: [[new TelegramButton('x', 'https://x.example', 'x')]],
        ))];
        yield 'a button with neither' => [self::orderShipped(content: new TelegramContent(
            'x',
            buttons: [[new TelegramButton('x')]],
        ))];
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

    /**
     * failed_precondition on a Telegram send is the bot or the chat refusing
     * — a blocked chat, a bot whose token Telegram refused — never a
     * suppressed recipient.
     */
    public function testATelegramFailedPreconditionIsNotASuppression(): void
    {
        $transport = new FakeTransport(self::refusal(400, 'failed_precondition', 'telegram: the chat blocked the bot'));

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
        $body['message']['deliveries'][0]['outcome'] = 'TELEGRAM_OUTCOME_SENT';
        // protobuf JSON writes an int64 as a string.
        $body['message']['deliveries'][0]['telegramMessageId'] = '9007199254740993';
        $body['message']['deliveries'][0]['sentAt'] = '2026-12-01T10:00:03Z';
        $body['message']['deliveries'][0]['attempts'] = 1;
        $transport = new FakeTransport(self::ok($body));

        $m = self::client($transport)->telegramMessage('m1');

        self::assertSame(self::BASE . '/panmail.v1.TelegramService/GetTelegramMessage', $transport->calls[0]['url']);
        self::assertSame(['id' => 'm1'], $transport->calls[0]['body']);
        $d = $m->deliveries[0];
        self::assertSame(TelegramOutcome::SENT, $d->outcome);
        self::assertSame(9007199254740993, $d->telegramMessageId);
        self::assertSame(1, $d->attempts);
        self::assertEquals(new \DateTimeImmutable('2026-12-01T10:00:03Z'), $d->sentAt);
    }

    public function testTelegramMessageReadsAFailure(): void
    {
        $body = self::queued('m1');
        $body['message']['deliveries'][0]['outcome'] = 'TELEGRAM_OUTCOME_FAILED';
        $body['message']['deliveries'][0]['failure'] = 'TELEGRAM_FAILURE_BLOCKED';
        $body['message']['deliveries'][0]['httpStatus'] = 403;
        $body['message']['deliveries'][0]['errorMessage'] = 'Forbidden: bot was blocked by the user';
        $transport = new FakeTransport(self::ok($body));

        $d = self::client($transport)->telegramMessage('m1')->deliveries[0];

        self::assertSame(TelegramOutcome::FAILED, $d->outcome);
        self::assertSame(TelegramFailure::BLOCKED, $d->failure);
        self::assertSame(403, $d->httpStatus);
        self::assertSame(0, $d->telegramMessageId);
    }

    /**
     * A message id that is not a number fails the read instead of reading as
     * zero, which would look like a message Telegram never took.
     */
    public function testTelegramMessageRefusesAMessageIdThatIsNotANumber(): void
    {
        $body = self::queued('m1');
        $body['message']['deliveries'][0]['telegramMessageId'] = '12x';
        $transport = new FakeTransport(self::ok($body));

        $this->expectException(TransportException::class);
        self::client($transport)->telegramMessage('m1');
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
