<?php

declare(strict_types=1);

namespace Panmail\Tests;

use PHPUnit\Framework\TestCase;
use Panmail\Client;
use Panmail\Exception\AuthException;
use Panmail\Exception\InvalidMessageException;
use Panmail\ProviderResponse;
use Panmail\ProviderResponseKind;
use Panmail\Transport\Response;

final class ProviderResponseTest extends TestCase
{
    private const BASE = 'https://mail.example.com';

    /**
     * A delivery's responses as the gateway writes them: a webhook has no
     * status, so protobuf JSON leaves it out.
     */
    private const ANSWERS = [
        [
            'kind' => 'PROVIDER_RESPONSE_KIND_SEND',
            'source' => 'Meta',
            'httpStatus' => 200,
            'body' => '{"messages":[{"id":"wamid.1"}]}',
            'at' => '2026-12-31T08:35:41Z',
        ],
        [
            'kind' => 'PROVIDER_RESPONSE_KIND_DELIVERY',
            'source' => 'Meta',
            'via' => 'webhook',
            'body' => '{"status":"delivered"}',
            'at' => '2026-12-31T08:35:44Z',
        ],
    ];

    /** @param array<string, mixed> $body */
    private static function transport(array $body, int $status = 200): FakeTransport
    {
        return new FakeTransport(
            new Response($status, ['content-type' => 'application/json'], json_encode($body, JSON_THROW_ON_ERROR))
        );
    }

    private static function client(FakeTransport $transport): Client
    {
        return new Client(self::BASE, 'test-key', ['transport' => $transport]);
    }

    /** @return list<ProviderResponse> */
    private static function want(): array
    {
        return [
            new ProviderResponse(
                ProviderResponseKind::SEND,
                'Meta',
                '',
                200,
                '{"messages":[{"id":"wamid.1"}]}',
                new \DateTimeImmutable('2026-12-31T08:35:41Z'),
            ),
            new ProviderResponse(
                ProviderResponseKind::DELIVERY,
                'Meta',
                'webhook',
                0,
                '{"status":"delivered"}',
                new \DateTimeImmutable('2026-12-31T08:35:44Z'),
            ),
        ];
    }

    public function testReadingASendBackCarriesProviderResponses(): void
    {
        $body = ['message' => [
            'id' => 'm1',
            'responses' => [self::ANSWERS[0]],
            'deliveries' => [['id' => 'd1', 'responses' => self::ANSWERS], ['id' => 'd2']],
        ]];

        $whatsApp = self::client(self::transport($body))->whatsAppMessage('m1');
        $telegram = self::client(self::transport($body))->telegramMessage('m1');
        $push = self::client(self::transport($body))->pushMessage('m1');

        foreach ([$whatsApp, $telegram, $push] as $message) {
            self::assertEquals(self::want(), $message->deliveries[0]->responses);
            self::assertSame([], $message->deliveries[1]->responses);
        }
        self::assertEquals([self::want()[0]], $whatsApp->responses);
    }

    public function testEventResponses(): void
    {
        $transport = self::transport(['event' => ['id' => 'ev_1'], 'responses' => self::ANSWERS]);

        self::assertEquals(self::want(), self::client($transport)->eventResponses('ev_1'));
        self::assertSame(self::BASE . '/panmail.v1.EventService/GetEvent', $transport->calls[0]['url']);
        self::assertSame(['id' => 'ev_1', 'omitMessage' => true], $transport->calls[0]['body']);
    }

    public function testEventResponsesIsEmptyWhenTheGatewayHasNone(): void
    {
        self::assertSame([], self::client(self::transport(['event' => ['id' => 'ev_1']]))->eventResponses('ev_1'));
    }

    public function testEventResponsesNeedsAnId(): void
    {
        $transport = self::transport([]);

        try {
            self::client($transport)->eventResponses('');
            self::fail('eventResponses accepted no id');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }

    public function testEventResponsesNeedsTheEventsReadScope(): void
    {
        $transport = self::transport(['code' => 'permission_denied', 'message' => 'requires scope events:read'], 403);

        $this->expectException(AuthException::class);
        $this->expectExceptionMessage('events:read');
        self::client($transport)->eventResponses('ev_1');
    }

    public function testKindsMatchTheSharedFixture(): void
    {
        $raw = file_get_contents(__DIR__ . '/../../testdata/provider-response-kinds.json');
        self::assertIsString($raw);

        /** @var array{constants: array<string, string>} $fixture */
        $fixture = json_decode($raw, true, 512, JSON_THROW_ON_ERROR);
        $expected = $fixture['constants'];
        $exported = (new \ReflectionClass(ProviderResponseKind::class))->getConstants();
        ksort($expected);
        ksort($exported);

        self::assertSame($expected, $exported);
    }
}
