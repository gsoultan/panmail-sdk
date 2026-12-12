<?php

declare(strict_types=1);

namespace Panmail\Tests;

use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;
use Panmail\Client;
use Panmail\Exception\ApiException;
use Panmail\Exception\AuthException;
use Panmail\Exception\IdempotencyKeyConflictException;
use Panmail\Exception\InvalidMessageException;
use Panmail\Exception\PanmailException;
use Panmail\Exception\SuppressedRecipientException;
use Panmail\Exception\TransportException;
use Panmail\Exception\WebhookException;
use Panmail\ParsedWebhook;
use Panmail\Push;
use Panmail\PushAttachment;
use Panmail\PushDelivery;
use Panmail\PushDevice;
use Panmail\PushEvent;
use Panmail\PushOutcome;
use Panmail\PushPlatform;
use Panmail\PushProviderHealth;
use Panmail\TriggerEvent;
use Panmail\Transport\Response;
use Panmail\Webhook;

final class PushTest extends TestCase
{
    private const BASE = 'https://mail.example.com';
    private const SECRET = 'whsec_test';
    private const PROVIDER = '3f1c2b7a-0000-4000-8000-0000000000f1';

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

    private static function shipped(string $key = 'order-1042/shipped'): Push
    {
        return new Push(
            providerId: self::PROVIDER,
            idempotencyKey: $key,
            devices: [new PushDevice('fcm-token-1', PushPlatform::ANDROID)],
            title: 'Your order shipped',
            body: 'It arrives Thursday.',
            recipientId: 'user-42',
        );
    }

    /** @return array<string, mixed> */
    private static function delivery(string $messageId): array
    {
        return [
            'id' => 'd1',
            'messageId' => $messageId,
            'providerId' => self::PROVIDER,
            'targetKind' => 'PUSH_TARGET_KIND_TOKEN',
            'targetDisplay' => 'fcm-toke…oken-1',
            'platform' => 'PUSH_PLATFORM_ANDROID',
            'recipientId' => 'user-42',
            'outcome' => 'PUSH_OUTCOME_QUEUED',
            'nextAttemptAt' => '2026-12-01T10:00:02Z',
            'createdAt' => '2026-12-01T10:00:02Z',
            'updatedAt' => '2026-12-01T10:00:02Z',
        ];
    }

    /** @return array<string, mixed> */
    private static function queued(string $messageId, bool $duplicate = false): array
    {
        return ['messageId' => $messageId, 'deliveries' => [self::delivery($messageId)], 'duplicate' => $duplicate];
    }

    private static function failedPush(Client $client, Push $push): PanmailException
    {
        try {
            $client->sendPush($push);
        } catch (PanmailException $e) {
            return $e;
        }
        self::fail('sendPush returned without an exception');
    }

    public function testSendPush(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        $result = self::client($transport)->sendPush(self::shipped());

        self::assertSame(self::BASE . '/panmail.v1.PushService/SendPush', $transport->calls[0]['url']);
        self::assertSame('test-key', $transport->calls[0]['headers']['X-API-Key']);
        $body = $transport->calls[0]['body'];
        self::assertSame('order-1042/shipped', $body['idempotencyKey']);
        self::assertSame(self::PROVIDER, $body['providerId']);
        self::assertSame([['token' => 'fcm-token-1', 'platform' => 'PUSH_PLATFORM_ANDROID']], $body['devices']);

        $at = new \DateTimeImmutable('2026-12-01T10:00:02Z');
        self::assertSame('m1', $result->messageId);
        self::assertFalse($result->duplicate);
        self::assertEquals([new PushDelivery(
            id: 'd1',
            messageId: 'm1',
            providerId: self::PROVIDER,
            targetDisplay: 'fcm-toke…oken-1',
            platform: PushPlatform::ANDROID,
            recipientId: 'user-42',
            outcome: PushOutcome::QUEUED,
            attempts: 0,
            nextAttemptAt: $at,
            errorCode: '',
            errorMessage: '',
            httpStatus: 0,
            fcmMessageId: '',
            skippedKnownInvalid: false,
            createdAt: $at,
            updatedAt: $at,
        )], $result->deliveries);
    }

    public function testSendPushCarriesWhatItIsGiven(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        self::client($transport)->sendPush(new Push(
            providerId: 'p1',
            idempotencyKey: 'k',
            topic: 'news',
            imageUrl: 'https://cdn.example.com/a.png',
            sound: 'default',
            androidChannelId: 'orders',
            data: ['order' => '1042'],
            attachments: [new PushAttachment('https://cdn.example.com/a.mp3', 'a.mp3', 'audio/mpeg', 9007199254740993)],
            collapseKey: 'orders',
            ttlSeconds: 3600,
            androidPriority: 'high',
            metadata: ['m' => '1'],
        ));

        $body = $transport->calls[0]['body'];
        self::assertSame('news', $body['topic']);
        self::assertSame('https://cdn.example.com/a.png', $body['imageUrl']);
        self::assertSame('default', $body['sound']);
        self::assertSame('orders', $body['androidChannelId']);
        self::assertSame('orders', $body['collapseKey']);
        self::assertSame(3600, $body['ttlSeconds']);
        self::assertSame('high', $body['androidPriority']);
        self::assertSame(['order' => '1042'], $body['data']);
        self::assertSame(['m' => '1'], $body['metadata']);
        self::assertArrayNotHasKey('devices', $body);
        // An int64 goes as a string, so no reader rounds it.
        self::assertSame('9007199254740993', $body['attachments'][0]['sizeBytes']);
    }

    public function testAnUnspecifiedPlatformIsLeftOut(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));
        $push = new Push(providerId: 'p1', idempotencyKey: 'k', devices: [new PushDevice('t')]);

        self::client($transport)->sendPush($push);

        self::assertSame([['token' => 't']], $transport->calls[0]['body']['devices']);
    }

    /** @return iterable<string, array{Push}> */
    public static function refusedPushes(): iterable
    {
        $device = [new PushDevice('t')];
        yield 'no key' => [new Push(providerId: 'p1', idempotencyKey: '', devices: $device)];
        yield 'a long key' => [new Push(providerId: 'p1', idempotencyKey: str_repeat('k', 201), devices: $device)];
        yield 'no provider' => [new Push(providerId: '', idempotencyKey: 'k', devices: $device)];
        yield 'no target' => [new Push(providerId: 'p1', idempotencyKey: 'k')];
        yield 'two targets' => [new Push(providerId: 'p1', idempotencyKey: 'k', devices: $device, topic: 'news')];
        yield 'no token' => [new Push(providerId: 'p1', idempotencyKey: 'k', devices: [new PushDevice('')])];
        yield 'http' => [new Push(providerId: 'p1', idempotencyKey: 'k', topic: 'news', attachments: [
            new PushAttachment('http://cdn.example.com/a.png'),
        ])];
        yield 'negative ttl' => [new Push(providerId: 'p1', idempotencyKey: 'k', topic: 'news', ttlSeconds: -1)];
    }

    #[DataProvider('refusedPushes')]
    public function testSendPushRefusesWhatTheGatewayWould(Push $push): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        self::assertInstanceOf(InvalidMessageException::class, self::failedPush(self::client($transport), $push));
        self::assertCount(0, $transport->calls);
    }

    public function testSendPushAcceptsTheLongestKey(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        self::client($transport)->sendPush(self::shipped(str_repeat('k', 200)));

        self::assertCount(1, $transport->calls);
    }

    public function testAPushThatCannotBeEncodedIsRefusedBeforeTheGatewayIsCalled(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));
        $push = new Push(providerId: 'p1', idempotencyKey: 'k', topic: 'news', title: "\xB1\x31");

        self::assertInstanceOf(InvalidMessageException::class, self::failedPush(self::client($transport), $push));
        self::assertCount(0, $transport->calls);
    }

    public function testSendPushReportsADuplicate(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m_first', true)));

        $result = self::client($transport)->sendPush(self::shipped());

        self::assertTrue($result->duplicate);
        self::assertSame('m_first', $result->messageId);
    }

    public function testAReusedPushKeyIsItsOwnRefusal(): void
    {
        $transport = new FakeTransport(self::refusal(409, 'already_exists', 'idempotency key reused for a different push'));

        self::assertInstanceOf(
            IdempotencyKeyConflictException::class,
            self::failedPush(self::client($transport), self::shipped())
        );
    }

    /**
     * failed_precondition is a suppressed recipient on the mail send. On a
     * push it is the gateway unable to read the provider's credentials.
     */
    public function testAPushFailedPreconditionIsNotASuppression(): void
    {
        $transport = new FakeTransport(self::refusal(400, 'failed_precondition', 'encryption unavailable'));

        $e = self::failedPush(self::client($transport), self::shipped());

        self::assertNotInstanceOf(SuppressedRecipientException::class, $e);
        self::assertInstanceOf(ApiException::class, $e);
        self::assertSame('failed_precondition', $e->connectCode);
    }

    public function testSendPushNamesAnAuthRefusal(): void
    {
        $transport = new FakeTransport(self::refusal(403, 'permission_denied', 'missing scope push:send'));

        self::assertInstanceOf(AuthException::class, self::failedPush(self::client($transport), self::shipped()));
    }

    public function testSendPushRetriesAnUnknownOutcomeWhenAsked(): void
    {
        $transport = new FakeTransport(self::dropped(), self::ok(self::queued('m_first', true)));

        $result = self::client($transport, ['transportRetries' => 1])->sendPush(self::shipped());

        self::assertSame('m_first', $result->messageId);
        self::assertCount(2, $transport->calls);
        foreach ($transport->calls as $call) {
            self::assertSame('order-1042/shipped', $call['body']['idempotencyKey']);
        }
    }

    public function testSendPushDoesNotRetryAnUnknownOutcomeByDefault(): void
    {
        $transport = new FakeTransport(self::dropped());

        self::assertInstanceOf(TransportException::class, self::failedPush(self::client($transport), self::shipped()));
        self::assertCount(1, $transport->calls);
    }

    public function testSendPushDoesNotRetryARefusal(): void
    {
        $transport = new FakeTransport(self::refusal(400, 'invalid_argument', 'bad token'));

        self::failedPush(self::client($transport, ['transportRetries' => 3]), self::shipped());

        self::assertCount(1, $transport->calls);
    }

    public function testPushMessage(): void
    {
        $delivery = self::delivery('m1');
        $delivery['outcome'] = 'PUSH_OUTCOME_INVALID_TOKEN';
        $delivery['errorCode'] = 'UNREGISTERED';
        $delivery['httpStatus'] = 404;
        $delivery['attempts'] = 1;
        $delivery['skippedKnownInvalid'] = true;
        $transport = new FakeTransport(self::ok(['message' => [
            'id' => 'm1',
            'providerId' => 'p1',
            'idempotencyKey' => 'k',
            'recipientId' => 'user-42',
            'targetKind' => 'PUSH_TARGET_KIND_TOKEN',
            'payloadJson' => '{}',
            'metadata' => ['order' => '1042'],
            'createdAt' => '2026-12-01T10:00:02Z',
            'deliveries' => [$delivery, 'not an object'],
        ]]));

        $m = self::client($transport)->pushMessage('m1');

        self::assertSame(self::BASE . '/panmail.v1.PushService/GetPushMessage', $transport->calls[0]['url']);
        self::assertSame(['id' => 'm1'], $transport->calls[0]['body']);
        self::assertSame('m1', $m->id);
        self::assertSame('p1', $m->providerId);
        self::assertSame('k', $m->idempotencyKey);
        self::assertSame('user-42', $m->recipientId);
        self::assertSame(['order' => '1042'], $m->metadata);
        self::assertEquals(new \DateTimeImmutable('2026-12-01T10:00:02Z'), $m->createdAt);
        self::assertCount(1, $m->deliveries);
        $d = $m->deliveries[0];
        self::assertSame(PushOutcome::INVALID_TOKEN, $d->outcome);
        self::assertSame('UNREGISTERED', $d->errorCode);
        self::assertSame(404, $d->httpStatus);
        self::assertSame(1, $d->attempts);
        self::assertTrue($d->skippedKnownInvalid);
    }

    public function testPushMessageNeedsAnId(): void
    {
        $transport = new FakeTransport(self::ok([]));

        $this->expectException(InvalidMessageException::class);
        try {
            self::client($transport)->pushMessage('');
        } finally {
            self::assertCount(0, $transport->calls);
        }
    }

    public function testPushMessageRefusesAnAnswerWithoutTheMessage(): void
    {
        $this->expectException(TransportException::class);

        self::client(new FakeTransport(self::ok([])))->pushMessage('m1');
    }

    public function testPushMessageLeavesNotFoundAsTheApiException(): void
    {
        $transport = new FakeTransport(self::refusal(404, 'not_found', 'push message not found'));

        try {
            self::client($transport)->pushMessage('m1');
            self::fail('pushMessage returned');
        } catch (ApiException $e) {
            self::assertSame(ApiException::class, $e::class);
            self::assertSame('not_found', $e->connectCode);
        }
    }

    public function testPushDeliveryEnumsTolerateNumbersAndAbsence(): void
    {
        $transport = new FakeTransport(self::ok(['messageId' => 'm1', 'deliveries' => [['id' => 'd1', 'outcome' => 99]]]));

        $d = self::client($transport)->sendPush(self::shipped())->deliveries[0];

        self::assertSame('99', $d->outcome);
        self::assertSame(PushPlatform::UNSPECIFIED, $d->platform);
        self::assertNull($d->nextAttemptAt);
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

    private static function envelopeWith(string $event, mixed $data): string
    {
        return json_encode([
            'event' => $event,
            'tenant_id' => '3f1c2b7a-0000-4000-8000-0000000000aa',
            'timestamp' => time(),
            'data' => $data,
        ], JSON_THROW_ON_ERROR);
    }

    public function testParseWebhookReadsAnInvalidToken(): void
    {
        $parsed = self::parse(self::gatewayBody('push_token_invalid'));

        self::assertSame(TriggerEvent::PUSH_TOKEN_INVALID, $parsed->webhook->event);
        self::assertEquals(new PushEvent(
            messageId: '0193b2f1-0000-7000-8000-0000000000b1',
            deliveryId: '0193b2f1-0000-7000-8000-0000000000d1',
            providerId: self::PROVIDER,
            recipientId: 'user-42',
            token: 'fcm-token-abcdefghijklmnopqrstuvwxyz',
            topic: '',
            condition: '',
            targetDisplay: 'fcm-toke…uvwxyz',
            platform: PushPlatform::ANDROID,
            outcome: PushOutcome::INVALID_TOKEN,
            attempts: 1,
            errorCode: 'UNREGISTERED',
            errorMessage: 'Requested entity was not found.',
            blame: 'token',
            fcmMessageId: '',
            nextAttemptAt: null,
            skippedKnownInvalid: false,
            metadata: ['order' => '1042'],
        ), $parsed->payload);
    }

    public function testParseWebhookReadsARetryingPush(): void
    {
        $event = self::parse(self::gatewayBody('push_retrying'))->payload;

        self::assertInstanceOf(PushEvent::class, $event);
        self::assertSame('news', $event->topic);
        self::assertSame('', $event->token);
        self::assertSame(PushOutcome::RETRYING, $event->outcome);
        self::assertSame('fcm', $event->blame);
        // A topic has no platform; that is the enum's zero, not an empty string.
        self::assertSame(PushPlatform::UNSPECIFIED, $event->platform);
        self::assertEquals(new \DateTimeImmutable('@1764583322'), $event->nextAttemptAt);
    }

    public function testParseWebhookReadsAnAcceptedPush(): void
    {
        $event = self::parse(self::gatewayBody('push_accepted'))->payload;

        self::assertInstanceOf(PushEvent::class, $event);
        self::assertSame(PushOutcome::ACCEPTED, $event->outcome);
        self::assertSame(PushPlatform::IOS, $event->platform);
        self::assertNotSame('', $event->fcmMessageId);
        self::assertNull($event->nextAttemptAt);
    }

    public function testParseWebhookReadsAProviderGoingUnhealthyAndBack(): void
    {
        self::assertEquals(new PushProviderHealth(
            providerId: self::PROVIDER,
            providerName: 'Android app',
            channel: 'PUSH',
            health: 'UNHEALTHY',
            since: new \DateTimeImmutable('@1764583202'),
            reason: 'UNAUTHENTICATED: Request had invalid authentication credentials.',
        ), self::parse(self::gatewayBody('provider_unhealthy'))->payload);

        $up = self::parse(self::gatewayBody('provider_recovered'))->payload;
        self::assertInstanceOf(PushProviderHealth::class, $up);
        self::assertSame('HEALTHY', $up->health);
        self::assertSame('', $up->reason);
    }

    /** @return iterable<string, array{string}> */
    public static function pushEvents(): iterable
    {
        foreach ([
            TriggerEvent::PUSH_ACCEPTED,
            TriggerEvent::PUSH_DELIVERED,
            TriggerEvent::PUSH_RETRYING,
            TriggerEvent::PUSH_FAILED,
            TriggerEvent::PUSH_TOKEN_INVALID,
        ] as $event) {
            yield $event => [$event];
        }
    }

    /** PUSH_DELIVERED is in the enum and never sent; if it ever is, it is a push event like the rest. */
    #[DataProvider('pushEvents')]
    public function testParseWebhookReadsEveryPushEventAsAPushEvent(string $event): void
    {
        $payload = self::parse(self::envelopeWith($event, [
            'outcome' => 'FAILED',
            'attempts' => 6,
            'skipped_known_invalid' => true,
        ]))->payload;

        self::assertInstanceOf(PushEvent::class, $payload);
        self::assertSame(PushOutcome::FAILED, $payload->outcome);
        self::assertTrue($payload->skippedKnownInvalid);
        self::assertSame([], $payload->metadata);
    }

    public function testParseWebhookTakesAFullOutcomeName(): void
    {
        $payload = self::parse(self::envelopeWith(TriggerEvent::PUSH_FAILED, [
            'outcome' => 'PUSH_OUTCOME_FAILED',
            'platform' => 'PUSH_PLATFORM_WEB',
        ]))->payload;

        self::assertInstanceOf(PushEvent::class, $payload);
        self::assertSame(PushOutcome::FAILED, $payload->outcome);
        self::assertSame(PushPlatform::WEB, $payload->platform);
    }

    /** @return iterable<string, array{string, mixed}> */
    public static function unreadablePushes(): iterable
    {
        yield 'push, no data' => [TriggerEvent::PUSH_FAILED, null];
        yield 'push, attempts a string' => [TriggerEvent::PUSH_FAILED, ['attempts' => 'six']];
        yield 'push, metadata a list' => [TriggerEvent::PUSH_FAILED, ['metadata' => ['a']]];
        yield 'push, metadata not strings' => [TriggerEvent::PUSH_FAILED, ['metadata' => ['a' => 1]]];
        yield 'push, skipped not a bool' => [TriggerEvent::PUSH_FAILED, ['skipped_known_invalid' => 'yes']];
        yield 'push, next attempt a string' => [TriggerEvent::PUSH_RETRYING, ['next_attempt_at' => 'soon']];
        yield 'provider, no data' => [TriggerEvent::PROVIDER_UNHEALTHY, null];
        yield 'provider, since a string' => [TriggerEvent::PROVIDER_UNHEALTHY, ['since' => 'yesterday']];
    }

    #[DataProvider('unreadablePushes')]
    public function testParseWebhookRefusesAPushInAShapeItCannotRead(string $event, mixed $data): void
    {
        $this->expectException(WebhookException::class);

        self::parse(self::envelopeWith($event, $data));
    }

    /** @return iterable<string, array{string, class-string}> */
    public static function pushFixtures(): iterable
    {
        yield 'outcomes' => ['push-outcomes.json', PushOutcome::class];
        yield 'platforms' => ['push-platforms.json', PushPlatform::class];
    }

    /** @param class-string $class */
    #[DataProvider('pushFixtures')]
    public function testPushConstantsMatchTheSharedFixtures(string $file, string $class): void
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
