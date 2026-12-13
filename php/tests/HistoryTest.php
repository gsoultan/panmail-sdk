<?php

declare(strict_types=1);

namespace Panmail\Tests;

use PHPUnit\Framework\TestCase;
use Panmail\Client;
use Panmail\Exception\ApiException;
use Panmail\Exception\InvalidMessageException;
use Panmail\Exception\WhatsAppWindowClosedException;
use Panmail\Transport\Response;
use Panmail\WhatsAppDirection;
use Panmail\WhatsAppOutcome;
use Panmail\WhatsAppReply;
use Panmail\WhatsAppStatus;

/** whatsAppHistory(), searchWhatsAppMessages(), uploadWhatsAppMedia() and the closed window. */
final class HistoryTest extends TestCase
{
    private const BASE = 'https://mail.example.com';

    private static function client(FakeTransport $transport): Client
    {
        return new Client(self::BASE, 'test-key', ['transport' => $transport]);
    }

    /** @param array<string, mixed> $body */
    private static function ok(array $body): Response
    {
        return new Response(200, ['content-type' => 'application/json'], json_encode($body, JSON_THROW_ON_ERROR));
    }

    private static function refused(string $message): Response
    {
        return new Response(400, [], json_encode(
            ['code' => 'failed_precondition', 'message' => $message],
            JSON_THROW_ON_ERROR,
        ));
    }

    public function testReplyAfterTheWindowIsWhatsAppWindowClosedException(): void
    {
        $transport = new FakeTransport(self::refused(
            'whatsapp: the customer last wrote more than 24 hours ago; only an approved template can be sent now',
        ));

        try {
            self::client($transport)->replyWhatsApp(new WhatsAppReply('c1', 'hi'));
            self::fail('replyWhatsApp returned');
        } catch (WhatsAppWindowClosedException $e) {
            self::assertSame('failed_precondition', $e->connectCode);
            self::assertSame(400, $e->status);
        }
        self::assertCount(1, $transport->calls);
    }

    public function testAnotherReplyRefusalIsNotAClosedWindow(): void
    {
        $transport = new FakeTransport(self::refused('whatsapp: this provider is disabled'));

        try {
            self::client($transport)->replyWhatsApp(new WhatsAppReply('c1', 'hi'));
            self::fail('replyWhatsApp returned');
        } catch (ApiException $e) {
            self::assertNotInstanceOf(WhatsAppWindowClosedException::class, $e);
        }
    }

    public function testWhatsAppHistory(): void
    {
        $transport = new FakeTransport(self::ok([
            'number' => '6281234567890',
            'customerName' => 'Budi',
            'conversations' => [[
                'id' => 'c1', 'providerId' => 'p1', 'customerNumber' => '6281234567890',
                'windowOpen' => true, 'windowClosesAt' => '2026-12-02T10:00:00Z', 'unread' => 2,
            ]],
            'items' => [
                [
                    'id' => 'd1', 'providerId' => 'p1', 'messageId' => 'm1',
                    'direction' => 'WHATS_APP_DIRECTION_OUTBOUND', 'type' => 'template',
                    'text' => 'Hi Budi, order 1042 shipped', 'templateName' => 'order_shipped',
                    'outcome' => 'WHATS_APP_OUTCOME_ACCEPTED', 'status' => 'WHATS_APP_STATUS_FAILED',
                    'errorMessage' => 'Not on WhatsApp: this number cannot receive WhatsApp messages',
                ],
                ['id' => 'cm1', 'conversationId' => 'c1', 'type' => 'text', 'text' => 'Where is it?'],
            ],
        ]));

        $history = self::client($transport)->whatsAppHistory(' 6281234567890 ', 'p1', 'order');

        self::assertSame(self::BASE . '/panmail.v1.WhatsAppService/GetWhatsAppHistory', $transport->calls[0]['url']);
        self::assertSame(
            ['number' => '6281234567890', 'providerId' => 'p1', 'query' => 'order'],
            $transport->calls[0]['body'],
        );
        self::assertSame('Budi', $history->customerName);
        self::assertCount(2, $history->items);
        $template = $history->items[0];
        self::assertTrue($template->isTemplate());
        self::assertSame('order_shipped', $template->templateName);
        self::assertSame(WhatsAppDirection::OUTBOUND, $template->direction);
        self::assertSame(WhatsAppOutcome::ACCEPTED, $template->outcome);
        self::assertSame(WhatsAppStatus::FAILED, $template->status);
        self::assertStringStartsWith('Not on WhatsApp', $template->errorMessage);
        self::assertSame(WhatsAppOutcome::UNSPECIFIED, $history->items[1]->outcome);

        $open = $history->openWindow('p1');
        self::assertNotNull($open);
        self::assertSame(2, $open->unread);
        self::assertSame('2026-12-02T10:00:00+00:00', $open->windowClosesAt?->format(DATE_ATOM));
        self::assertNull($history->openWindow('p2'));
    }

    public function testWhatsAppHistoryNeedsANumber(): void
    {
        $transport = new FakeTransport(self::ok([]));

        try {
            self::client($transport)->whatsAppHistory('  ');
            self::fail('a history without a number was asked for');
        } catch (InvalidMessageException) {
        }
        self::assertCount(0, $transport->calls);
    }

    public function testSearchWhatsAppMessages(): void
    {
        $transport = new FakeTransport(self::ok(['hits' => [[
            'message' => ['id' => 'cm1', 'conversationId' => 'c1', 'text' => 'invoice paid'],
            'conversation' => ['id' => 'c1', 'customerName' => 'Budi'],
        ]]]));

        $hits = self::client($transport)->searchWhatsAppMessages('invoice', '', 20);

        self::assertSame(['query' => 'invoice', 'pageSize' => 20], $transport->calls[0]['body']);
        self::assertCount(1, $hits);
        self::assertSame('invoice paid', $hits[0]->message->text);
        self::assertSame('Budi', $hits[0]->conversation->customerName);
        self::assertFalse($hits[0]->conversation->windowOpen);
    }

    public function testSearchWhatsAppMessagesChecksItsBounds(): void
    {
        $transport = new FakeTransport(self::ok([]));
        $client = self::client($transport);
        foreach ([['a', 0], [str_repeat('a', 101), 0], ['invoice', 101], ['invoice', -1]] as [$query, $limit]) {
            try {
                $client->searchWhatsAppMessages($query, '', $limit);
                self::fail("the search $query/$limit was taken");
            } catch (InvalidMessageException) {
            }
        }
        self::assertCount(0, $transport->calls);
    }

    public function testUploadWhatsAppMedia(): void
    {
        $transport = new FakeTransport(self::ok(['url' => 'https://qontak.example/files/invoice.pdf']));

        $url = self::client($transport)->uploadWhatsAppMedia('p1', 'invoice.pdf', '%PDF-1.7');

        self::assertSame('https://qontak.example/files/invoice.pdf', $url);
        self::assertSame(self::BASE . '/panmail.v1.WhatsAppService/UploadWhatsAppMedia', $transport->calls[0]['url']);
        self::assertSame(
            ['providerId' => 'p1', 'fileName' => 'invoice.pdf', 'content' => base64_encode('%PDF-1.7')],
            $transport->calls[0]['body'],
        );
    }

    public function testUploadWhatsAppMediaChecksTheFile(): void
    {
        $transport = new FakeTransport(self::ok([]));
        $client = self::client($transport);
        foreach ([['', 'a.pdf', 'x'], ['p1', ' ', 'x'], ['p1', 'a.pdf', '']] as [$provider, $name, $content]) {
            try {
                $client->uploadWhatsAppMedia($provider, $name, $content);
                self::fail('the upload was taken');
            } catch (InvalidMessageException) {
            }
        }
        self::assertCount(0, $transport->calls);
    }
}
