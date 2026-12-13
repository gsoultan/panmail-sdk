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
use Panmail\Transport\Response;
use Panmail\Webhook;
use Panmail\WhatsApp;
use Panmail\WhatsAppButtonParam;
use Panmail\WhatsAppDelivery;
use Panmail\WhatsAppEvent;
use Panmail\WhatsAppHeaderParam;
use Panmail\WhatsAppInbound;
use Panmail\WhatsAppMode;
use Panmail\WhatsAppOutcome;
use Panmail\WhatsAppRecipient;
use Panmail\WhatsAppStatus;
use Panmail\WhatsAppTemplateStatus;

final class WhatsAppTest extends TestCase
{
    private const BASE = 'https://mail.example.com';
    private const SECRET = 'whsec_test';
    private const PROVIDER = '3f1c2b7a-0000-4000-8000-0000000000f2';
    private const TEMPLATE = '0193b2f1-0000-7000-8000-0000000000c6';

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

    private static function invoiceReady(
        string $key = 'invoice-1042/ready',
        string $mode = '',
        ?\DateTimeInterface $sendAt = null,
    ): WhatsApp {
        return new WhatsApp(
            providerId: self::PROVIDER,
            templateId: self::TEMPLATE,
            idempotencyKey: $key,
            recipients: [new WhatsAppRecipient('6281234567890', 'Ana', ['Ana', 'INV-1042'])],
            mode: $mode,
            sendAt: $sendAt,
        );
    }

    /** @return array<string, mixed> */
    private static function queued(string $messageId, bool $duplicate = false): array
    {
        return [
            'message' => [
                'id' => $messageId,
                'providerId' => self::PROVIDER,
                'idempotencyKey' => 'invoice-1042/ready',
                'mode' => 'WHATS_APP_SEND_MODE_DIRECT',
                'templateId' => self::TEMPLATE,
                'templateName' => 'invoice_ready',
                'language' => 'id',
                'recipients' => 1,
                'createdAt' => '2026-12-01T10:00:02Z',
                'deliveries' => [[
                    'id' => 'd1',
                    'messageId' => $messageId,
                    'providerId' => self::PROVIDER,
                    'toNumber' => '6281234567890',
                    'toName' => 'Ana',
                    'outcome' => 'WHATS_APP_OUTCOME_QUEUED',
                    'nextAttemptAt' => '2026-12-01T10:00:02Z',
                    'createdAt' => '2026-12-01T10:00:02Z',
                    'updatedAt' => '2026-12-01T10:00:02Z',
                ]],
            ],
            'duplicate' => $duplicate,
        ];
    }

    private static function failedSend(Client $client, WhatsApp $send): PanmailException
    {
        try {
            $client->sendWhatsApp($send);
        } catch (PanmailException $e) {
            return $e;
        }
        self::fail('sendWhatsApp returned without an exception');
    }

    public function testSendWhatsApp(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        $result = self::client($transport)->sendWhatsApp(self::invoiceReady());

        self::assertSame(self::BASE . '/panmail.v1.WhatsAppService/SendWhatsApp', $transport->calls[0]['url']);
        $body = $transport->calls[0]['body'];
        self::assertSame('invoice-1042/ready', $body['idempotencyKey']);
        self::assertSame(WhatsAppMode::DIRECT, $body['mode']);
        self::assertSame(self::TEMPLATE, $body['templateId']);
        self::assertSame([['number' => '6281234567890', 'name' => 'Ana', 'values' => ['Ana', 'INV-1042']]], $body['recipients']);
        self::assertArrayNotHasKey('sendAt', $body);

        $at = new \DateTimeImmutable('2026-12-01T10:00:02Z');
        self::assertFalse($result->duplicate);
        $m = $result->message;
        self::assertSame('m1', $m->id);
        self::assertSame(WhatsAppMode::DIRECT, $m->mode);
        self::assertSame('invoice_ready', $m->templateName);
        self::assertSame(1, $m->recipients);
        self::assertSame('WHATS_APP_BULK_STATE_UNSPECIFIED', $m->bulkState);
        self::assertEquals([new WhatsAppDelivery(
            id: 'd1',
            messageId: 'm1',
            providerId: self::PROVIDER,
            toNumber: '6281234567890',
            toName: 'Ana',
            outcome: WhatsAppOutcome::QUEUED,
            status: WhatsAppStatus::UNSPECIFIED,
            statusAt: null,
            attempts: 0,
            nextAttemptAt: $at,
            broadcastId: '',
            whatsappMessageId: '',
            httpStatus: 0,
            errorMessage: '',
            createdAt: $at,
            updatedAt: $at,
        )], $m->deliveries);
    }

    public function testSendWhatsAppCarriesABulkSend(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));
        $send = new WhatsApp(
            providerId: self::PROVIDER,
            templateId: self::TEMPLATE,
            idempotencyKey: 'k',
            recipients: [new WhatsAppRecipient('6281234567890')],
            mode: WhatsAppMode::BULK,
            name: 'December invoices',
            headerFormat: 'DOCUMENT',
            headerParams: [new WhatsAppHeaderParam('url', 'https://cdn.example.com/i.pdf')],
            buttons: [new WhatsAppButtonParam('0', 'url', '1042')],
            sendAt: new \DateTimeImmutable('2026-12-02T01:00:00+07:00'),
            metadata: ['batch' => 'dec'],
        );

        self::client($transport)->sendWhatsApp($send);

        $body = $transport->calls[0]['body'];
        self::assertSame(WhatsAppMode::BULK, $body['mode']);
        self::assertSame('December invoices', $body['name']);
        self::assertSame('2026-12-01T18:00:00Z', $body['sendAt']);
        self::assertSame('DOCUMENT', $body['headerFormat']);
        self::assertSame([['key' => 'url', 'value' => 'https://cdn.example.com/i.pdf']], $body['headerParams']);
        self::assertSame([['value' => '1042', 'index' => '0', 'type' => 'url']], $body['buttons']);
        self::assertSame(['batch' => 'dec'], $body['metadata']);
        self::assertSame([['number' => '6281234567890']], $body['recipients']);
    }

    /** @return iterable<string, array{WhatsApp}> */
    public static function refused(): iterable
    {
        yield 'no key' => [self::invoiceReady('')];
        yield 'a long key' => [self::invoiceReady(str_repeat('k', 201))];
        yield 'no provider' => [new WhatsApp('', self::TEMPLATE, 'k', [new WhatsAppRecipient('6281234567890')])];
        yield 'no template' => [new WhatsApp(self::PROVIDER, '', 'k', [new WhatsAppRecipient('6281234567890')])];
        yield 'no recipients' => [new WhatsApp(self::PROVIDER, self::TEMPLATE, 'k', [])];
        yield 'no number' => [new WhatsApp(self::PROVIDER, self::TEMPLATE, 'k', [new WhatsAppRecipient('', 'Ana')])];
        yield 'an unknown mode' => [self::invoiceReady(mode: 'BULK')];
        yield 'a scheduled direct' => [self::invoiceReady(sendAt: new \DateTimeImmutable('+1 hour'))];
    }

    #[DataProvider('refused')]
    public function testSendWhatsAppRefusesWhatTheGatewayWould(WhatsApp $send): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        self::assertInstanceOf(InvalidMessageException::class, self::failedSend(self::client($transport), $send));
        self::assertCount(0, $transport->calls);
    }

    public function testSendWhatsAppReportsADuplicate(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m_first', true)));

        $result = self::client($transport)->sendWhatsApp(self::invoiceReady());

        self::assertTrue($result->duplicate);
        self::assertSame('m_first', $result->message->id);
    }

    public function testSendWhatsAppRefusesAnAnswerWithoutTheMessage(): void
    {
        $transport = new FakeTransport(self::ok([]));

        self::assertInstanceOf(TransportException::class, self::failedSend(self::client($transport), self::invoiceReady()));
    }

    public function testAReusedWhatsAppKeyIsItsOwnRefusal(): void
    {
        $transport = new FakeTransport(self::refusal(409, 'already_exists', 'idempotency key reused for a different send'));

        self::assertInstanceOf(
            IdempotencyKeyConflictException::class,
            self::failedSend(self::client($transport), self::invoiceReady())
        );
    }

    /**
     * failed_precondition on a WhatsApp send is Qontak, or the provider's
     * credentials, refusing — never a suppressed recipient.
     */
    public function testAWhatsAppFailedPreconditionIsNotASuppression(): void
    {
        $transport = new FakeTransport(self::refusal(400, 'failed_precondition', 'qontak: 422 template is not approved'));

        $e = self::failedSend(self::client($transport), self::invoiceReady());

        self::assertNotInstanceOf(SuppressedRecipientException::class, $e);
        self::assertInstanceOf(ApiException::class, $e);
        self::assertSame('failed_precondition', $e->connectCode);
    }

    public function testSendWhatsAppRetriesAnUnknownOutcomeOnlyWhenAsked(): void
    {
        $transport = new FakeTransport(self::dropped(), self::ok(self::queued('m_first', true)));

        $result = self::client($transport, ['transportRetries' => 1])->sendWhatsApp(self::invoiceReady());

        self::assertSame('m_first', $result->message->id);
        self::assertCount(2, $transport->calls);
        foreach ($transport->calls as $call) {
            self::assertSame('invoice-1042/ready', $call['body']['idempotencyKey']);
        }

        $once = new FakeTransport(self::dropped());
        self::assertInstanceOf(TransportException::class, self::failedSend(self::client($once), self::invoiceReady()));
        self::assertCount(1, $once->calls);
    }

    public function testSendWhatsAppDoesNotRetryARefusal(): void
    {
        $transport = new FakeTransport(self::refusal(400, 'invalid_argument', 'template invoice_ready takes 2 values'));

        self::failedSend(self::client($transport, ['transportRetries' => 3]), self::invoiceReady());

        self::assertCount(1, $transport->calls);
    }

    public function testWhatsAppMessage(): void
    {
        $body = self::queued('m1');
        $body['message']['mode'] = 'WHATS_APP_SEND_MODE_BULK';
        $body['message']['bulkState'] = 'WHATS_APP_BULK_STATE_SENT';
        $body['message']['broadcastId'] = 'b1';
        $body['message']['deliveries'][0]['outcome'] = 'WHATS_APP_OUTCOME_ACCEPTED';
        $body['message']['deliveries'][0]['status'] = 'WHATS_APP_STATUS_READ';
        $body['message']['deliveries'][0]['whatsappMessageId'] = 'wamid.1';
        $transport = new FakeTransport(self::ok($body));

        $m = self::client($transport)->whatsAppMessage('m1');

        self::assertSame(self::BASE . '/panmail.v1.WhatsAppService/GetWhatsAppMessage', $transport->calls[0]['url']);
        self::assertSame(['id' => 'm1'], $transport->calls[0]['body']);
        self::assertSame(WhatsAppMode::BULK, $m->mode);
        self::assertSame('WHATS_APP_BULK_STATE_SENT', $m->bulkState);
        self::assertSame('b1', $m->broadcastId);
        self::assertSame(WhatsAppOutcome::ACCEPTED, $m->deliveries[0]->outcome);
        self::assertSame(WhatsAppStatus::READ, $m->deliveries[0]->status);
        self::assertSame('wamid.1', $m->deliveries[0]->whatsappMessageId);
    }

    public function testWhatsAppMessageNeedsAnId(): void
    {
        $transport = new FakeTransport(self::ok(self::queued('m1')));

        try {
            self::client($transport)->whatsAppMessage('');
            self::fail('whatsAppMessage accepted no id');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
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

    public function testParseWebhookReadsAWhatsAppStatus(): void
    {
        $event = self::parse(self::gatewayBody('whatsapp_status'))->payload;

        self::assertEquals(new WhatsAppEvent(
            messageId: '0193b2f1-0000-7000-8000-0000000000c1',
            deliveryId: '0193b2f1-0000-7000-8000-0000000000c2',
            providerId: self::PROVIDER,
            mode: WhatsAppMode::DIRECT,
            templateName: 'invoice_ready',
            toNumber: '6281234567890',
            toName: 'Ana',
            recipients: 0,
            outcome: WhatsAppOutcome::ACCEPTED,
            status: WhatsAppStatus::READ,
            broadcastId: 'b6f4c1d2-0000-4000-8000-000000000001',
            whatsappMessageId: 'wamid.HBgNNjI4MTIzNDU2Nzg5MBUCABEYEjA=',
            attempts: 1,
            errorMessage: '',
            metadata: [],
        ), $event);
    }

    public function testParseWebhookReadsAnAcceptedWhatsAppSend(): void
    {
        $event = self::parse(self::gatewayBody('whatsapp_accepted'))->payload;

        self::assertInstanceOf(WhatsAppEvent::class, $event);
        self::assertSame(WhatsAppOutcome::ACCEPTED, $event->outcome);
        self::assertSame(WhatsAppStatus::UNSPECIFIED, $event->status);
        self::assertSame(['order' => '1042'], $event->metadata);
    }

    public function testParseWebhookReadsAFailedBulkWhatsAppSend(): void
    {
        $event = self::parse(self::gatewayBody('whatsapp_bulk_failed'))->payload;

        self::assertInstanceOf(WhatsAppEvent::class, $event);
        self::assertSame(WhatsAppMode::BULK, $event->mode);
        self::assertSame(1200, $event->recipients);
        self::assertSame('', $event->toNumber);
        self::assertSame(WhatsAppOutcome::FAILED, $event->outcome);
        self::assertStringContainsString('row 12', $event->errorMessage);
    }

    public function testParseWebhookReadsAWhatsAppMessageReceived(): void
    {
        $event = self::parse(self::gatewayBody('whatsapp_message_received'))->payload;

        self::assertEquals(new WhatsAppInbound(
            providerId: self::PROVIDER,
            conversationId: '0193b2f1-0000-7000-8000-0000000000c4',
            messageId: '0193b2f1-0000-7000-8000-0000000000c5',
            roomId: 'd1a2b3c4-0000-4000-8000-000000000002',
            from: '6281234567890',
            name: 'Ana',
            type: 'text',
            text: 'Is my order on its way?',
            mediaUrl: '',
            replyBefore: (new \DateTimeImmutable('@1764669602'))->setTimezone(new \DateTimeZone('UTC')),
            receivedAt: (new \DateTimeImmutable('@1764583202'))->setTimezone(new \DateTimeZone('UTC')),
        ), $event);
    }

    public function testParseWebhookReadsAWhatsAppTemplateStatus(): void
    {
        $event = self::parse(self::gatewayBody('whatsapp_template_status'))->payload;

        self::assertEquals(new WhatsAppTemplateStatus(
            providerId: self::PROVIDER,
            templateId: self::TEMPLATE,
            name: 'invoice_ready',
            language: 'id',
            category: 'UTILITY',
            status: 'APPROVED',
        ), $event);
    }

    public function testParseWebhookReadsAWhatsAppProviderGoingUnhealthy(): void
    {
        $event = self::parse(self::gatewayBody('whatsapp_provider_unhealthy'))->payload;

        self::assertInstanceOf(PushProviderHealth::class, $event);
        self::assertSame('WHATSAPP', $event->channel);
        self::assertSame('UNHEALTHY', $event->health);
        self::assertSame('Customer care', $event->providerName);
    }

    /** @return iterable<string, array{string, class-string}> */
    public static function whatsAppFixtures(): iterable
    {
        yield 'outcomes' => ['whatsapp-outcomes.json', WhatsAppOutcome::class];
        yield 'statuses' => ['whatsapp-statuses.json', WhatsAppStatus::class];
    }

    /** @param class-string $class */
    #[DataProvider('whatsAppFixtures')]
    public function testWhatsAppConstantsMatchTheSharedFixtures(string $file, string $class): void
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
