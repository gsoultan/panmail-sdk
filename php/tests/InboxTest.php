<?php

declare(strict_types=1);

namespace Panmail\Tests;

use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;
use Panmail\Client;
use Panmail\Exception\ApiException;
use Panmail\Exception\InvalidMessageException;
use Panmail\Exception\TransportException;
use Panmail\Exception\WhatsAppWindowClosedException;
use Panmail\Push;
use Panmail\PushDevice;
use Panmail\PushOutcome;
use Panmail\PushPlatform;
use Panmail\Transport\Response;
use Panmail\WhatsAppDirection;
use Panmail\WhatsAppReply;
use Panmail\WhatsAppStatus;

/** validatePush(), replyWhatsApp() and whatsAppTemplates(). */
final class InboxTest extends TestCase
{
    private const BASE = 'https://mail.example.com';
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

    private static function dropped(): TransportException
    {
        return new TransportException('panmail: the request did not complete: connection reset by peer');
    }

    private static function shipped(): Push
    {
        return new Push(
            providerId: self::PROVIDER,
            idempotencyKey: 'order-1042/shipped',
            devices: [new PushDevice('fcm-token-1', PushPlatform::ANDROID)],
            title: 'Your order shipped',
            body: 'It arrives Thursday.',
        );
    }

    public function testValidatePush(): void
    {
        $transport = new FakeTransport(self::ok(['deliveries' => [[
            'id' => 'd1',
            'platform' => 'PUSH_PLATFORM_ANDROID',
            'outcome' => 'PUSH_OUTCOME_ACCEPTED',
        ]]]));

        $deliveries = self::client($transport)->validatePush(self::shipped());

        self::assertSame(self::BASE . '/panmail.v1.PushService/ValidatePush', $transport->calls[0]['url']);
        self::assertSame('order-1042/shipped', $transport->calls[0]['body']['push']['idempotencyKey']);
        self::assertSame('Your order shipped', $transport->calls[0]['body']['push']['title']);
        self::assertCount(1, $deliveries);
        self::assertSame(PushOutcome::ACCEPTED, $deliveries[0]->outcome);
        self::assertSame(PushPlatform::ANDROID, $deliveries[0]->platform);
    }

    public function testValidatePushChecksThePushFirst(): void
    {
        $transport = new FakeTransport(self::ok([]));
        $push = new Push(providerId: self::PROVIDER, idempotencyKey: 'k', devices: []);

        try {
            self::client($transport)->validatePush($push);
            self::fail('validatePush took a push with no target');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }

    public function testValidatePushRetriesAnUnknownOutcomeWhenAsked(): void
    {
        $transport = new FakeTransport(self::dropped(), self::ok(['deliveries' => []]));

        self::assertSame([], self::client($transport, ['transportRetries' => 1])->validatePush(self::shipped()));
        self::assertCount(2, $transport->calls);
    }

    public function testReplyWhatsApp(): void
    {
        $transport = new FakeTransport(self::ok(['message' => [
            'id' => 'cm1',
            'conversationId' => 'c1',
            'direction' => 'WHATS_APP_DIRECTION_OUTBOUND',
            'senderName' => 'Support',
            'type' => 'text',
            'text' => 'On its way.',
            'status' => 'WHATS_APP_STATUS_SENT',
            'createdAt' => '2026-12-01T10:00:02Z',
        ]]));

        $message = self::client($transport)->replyWhatsApp(new WhatsAppReply('c1', 'On its way.'));

        self::assertSame(self::BASE . '/panmail.v1.WhatsAppService/ReplyWhatsApp', $transport->calls[0]['url']);
        self::assertSame(['conversationId' => 'c1', 'type' => 'text', 'text' => 'On its way.'], $transport->calls[0]['body']);
        self::assertSame('cm1', $message->id);
        self::assertSame(WhatsAppDirection::OUTBOUND, $message->direction);
        self::assertSame(WhatsAppStatus::SENT, $message->status);
        self::assertSame('2026-12-01T10:00:02+00:00', $message->createdAt?->format(DATE_ATOM));
    }

    public function testReplyWhatsAppSendsMedia(): void
    {
        $transport = new FakeTransport(self::ok(['message' => ['id' => 'cm2', 'direction' => 9]]));

        $message = self::client($transport)->replyWhatsApp(
            new WhatsAppReply('c1', 'Your receipt', 'Image', 'https://cdn.example.com/r.png'),
        );

        self::assertSame('image', $transport->calls[0]['body']['type']);
        self::assertSame('https://cdn.example.com/r.png', $transport->calls[0]['body']['mediaUrl']);
        self::assertSame('9', $message->direction);
        self::assertSame(WhatsAppStatus::UNSPECIFIED, $message->status);
    }

    /** @return iterable<string, array{WhatsAppReply}> */
    public static function badReplies(): iterable
    {
        yield 'no conversation' => [new WhatsAppReply('', 'hi')];
        yield 'empty text' => [new WhatsAppReply('c1', '  ')];
        yield 'text with media' => [new WhatsAppReply('c1', 'hi', WhatsAppReply::TEXT, 'https://x.example/a.png')];
        yield 'media without url' => [new WhatsAppReply('c1', '', WhatsAppReply::IMAGE)];
        yield 'media over http' => [new WhatsAppReply('c1', '', WhatsAppReply::VIDEO, 'http://x.example/a.mp4')];
        yield 'unknown type' => [new WhatsAppReply('c1', '', 'sticker', 'https://x.example/a.webp')];
        yield 'text over the limit' => [new WhatsAppReply('c1', str_repeat('é', 4097))];
    }

    #[DataProvider('badReplies')]
    public function testReplyWhatsAppRefusesWhatTheGatewayWould(WhatsAppReply $reply): void
    {
        $transport = new FakeTransport(self::ok([]));

        try {
            self::client($transport)->replyWhatsApp($reply);
            self::fail('the reply was taken');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }

    public function testReplyWhatsAppTakesTheLongestText(): void
    {
        $reply = new WhatsAppReply('c1', str_repeat('é', 4096));

        self::assertSame('text', $reply->toArray()['type']);
    }

    public function testReplyWhatsAppLeavesTheClosedWindowAsTheApiException(): void
    {
        $transport = new FakeTransport(new Response(400, [], json_encode(
            ['code' => 'failed_precondition', 'message' => 'the 24-hour window has closed'],
            JSON_THROW_ON_ERROR,
        )));

        try {
            self::client($transport)->replyWhatsApp(new WhatsAppReply('c1', 'hi'));
            self::fail('replyWhatsApp returned');
        } catch (ApiException $e) {
            self::assertInstanceOf(WhatsAppWindowClosedException::class, $e);
            self::assertSame('failed_precondition', $e->connectCode);
        }
    }

    public function testReplyWhatsAppIsNeverRetried(): void
    {
        $transport = new FakeTransport(self::dropped());

        try {
            self::client($transport, ['transportRetries' => 3])->replyWhatsApp(new WhatsAppReply('c1', 'hi'));
            self::fail('replyWhatsApp returned');
        } catch (TransportException) {
        }
        self::assertCount(1, $transport->calls);
    }

    public function testReplyWhatsAppRefusesAnAnswerWithoutTheMessage(): void
    {
        $this->expectException(TransportException::class);

        self::client(new FakeTransport(self::ok([])))->replyWhatsApp(new WhatsAppReply('c1', 'hi'));
    }

    public function testWhatsAppTemplates(): void
    {
        $transport = new FakeTransport(self::ok(['templates' => [
            [
                'id' => 't1', 'providerId' => 'p1', 'name' => 'order_shipped', 'language' => 'en',
                'category' => 'UTILITY', 'status' => 'APPROVED', 'body' => 'Hi {{1}}, order {{2}} shipped.',
                'headerJson' => '{"format":"IMAGE"}', 'variables' => 2, 'updatedAt' => '2026-12-01T10:00:02Z',
            ],
            ['id' => 't2', 'name' => 'promo', 'status' => 'PENDING'],
        ]]));

        $templates = self::client($transport)->whatsAppTemplates('p1');

        self::assertSame(self::BASE . '/panmail.v1.WhatsAppService/ListWhatsAppTemplates', $transport->calls[0]['url']);
        self::assertSame(['providerId' => 'p1'], $transport->calls[0]['body']);
        self::assertCount(2, $templates);
        self::assertSame('order_shipped', $templates[0]->name);
        self::assertSame(2, $templates[0]->variables);
        self::assertSame('{"format":"IMAGE"}', $templates[0]->headerJson);
        self::assertTrue($templates[0]->approved());
        self::assertFalse($templates[1]->approved());
        self::assertSame(0, $templates[1]->variables);
    }

    public function testWhatsAppTemplatesNeedsAProvider(): void
    {
        $transport = new FakeTransport(self::ok([]));

        try {
            self::client($transport)->whatsAppTemplates('');
            self::fail('whatsAppTemplates took no provider');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }
}
