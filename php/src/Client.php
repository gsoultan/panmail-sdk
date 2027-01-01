<?php

declare(strict_types=1);

namespace Panmail;

use Panmail\Exception\ApiException;
use Panmail\Exception\AuthException;
use Panmail\Exception\BacklogFullException;
use Panmail\Exception\IdempotencyKeyConflictException;
use Panmail\Exception\InvalidMessageException;
use Panmail\Exception\NotReadyException;
use Panmail\Exception\RateLimitedException;
use Panmail\Exception\SuppressedRecipientException;
use Panmail\Exception\TransportException;
use Panmail\Exception\WhatsAppWindowClosedException;
use Panmail\Transport\CurlTransport;
use Panmail\Transport\Response;
use Panmail\Transport\Transport;

use JsonException;

/**
 * Sends mail through a panmail gateway.
 *
 * It talks to the same endpoint the web UI uses, authenticating with an API
 * key rather than a session. Create the key in Settings → API Keys with the
 * email:send scope; the key carries the tenant, so there is nothing else to
 * configure.
 *
 *     $client = new Client('https://mail.example.com', getenv('PANMAIL_API_KEY'));
 *     $result = $client->send(new Message(
 *         providerId: '0f8b...',
 *         from: 'noreply@example.com',
 *         to: ['someone@example.org'],
 *         subject: 'Your receipt',
 *         html: '<p>Thanks for your order.</p>',
 *     ));
 *
 * send() returns once the gateway has written the message to its outbox, not
 * once it has been delivered: $result->messageId is what later delivery events
 * and webhooks are keyed by.
 *
 * listProviders() returns the ids providerId takes, for a key that also holds
 * the providers:read scope.
 *
 * # Retries
 *
 * This client does not retry a send whose outcome it does not know unless the
 * send carries an idempotency key. Without one a retry after a timeout or a
 * dropped connection is a retry of a message that may already be on its way to
 * the recipient. With one the gateway answers a repeat with the message it
 * already accepted, and the transportRetries option turns that on. A refusal
 * — the gateway says plainly that it did not accept the message — is safe to
 * repeat either way, and the rateLimitRetries option waits out a rate limit.
 */
final class Client
{
    /**
     * Not Authorization on purpose. That header carries a dashboard session,
     * and a key sent as a bearer token is rejected as a malformed session
     * rather than as a bad key — a confusing way to learn you used the wrong
     * header.
     */
    private const API_KEY_HEADER = 'X-API-Key';

    /**
     * The Connect route for EmailService.SendEmail. Connect derives it from
     * the proto package and service name, so it changes only if the proto does.
     */
    private const SEND_PROCEDURE = '/panmail.v1.EmailService/SendEmail';

    /**
     * The Connect route for EmailProviderService.ListEmailProviders, the
     * procedure the dashboard's Email Providers page reads from.
     */
    private const LIST_PROVIDERS_PROCEDURE = '/panmail.v1.EmailProviderService/ListEmailProviders';

    /**
     * How many providers each request asks for. listProviders() returns the
     * whole list either way, so this decides only how many round trips that
     * takes and how much of the transport's 1 MiB response bound each provider
     * may use: about 20 KB apiece, which one exceeds only with an
     * allowedSenders list running to around a thousand entries.
     */
    private const PROVIDER_PAGE_SIZE = 50;

    /**
     * Bounds how long listProviders() follows the gateway's page tokens. It is
     * there for a gateway, or something in front of one, that never stops
     * handing them out: without it the loop is unbounded, and so is the memory
     * holding what it has read. At PROVIDER_PAGE_SIZE a page that is 10,000
     * providers, which is a platform rather than a tenant.
     */
    private const MAX_PROVIDER_PAGES = 200;

    /**
     * The Connect route for EventService.ListEvents, the procedure the
     * dashboard's delivery views read from.
     */
    private const LIST_EVENTS_PROCEDURE = '/panmail.v1.EventService/ListEvents';
    private const GET_EVENT_PROCEDURE = '/panmail.v1.EventService/GetEvent';

    /**
     * How many events each request asks for. The gateway's PostgreSQL store
     * caps a page at 500; a message's history is rarely more than a handful of
     * events per recipient, so one page is the usual case.
     */
    private const EVENT_PAGE_SIZE = 100;

    /**
     * Bounds how long messageEvents() follows the gateway's page tokens, for
     * the reason MAX_PROVIDER_PAGES does. At EVENT_PAGE_SIZE that is 5,000
     * events for one message.
     */
    private const MAX_EVENT_PAGES = 50;

    /**
     * The two SuppressionService procedures this client calls. The service
     * also adds, imports and lists; a sender needs none of it.
     */
    private const CHECK_SUPPRESSION_PROCEDURE = '/panmail.v1.SuppressionService/CheckSuppression';
    private const REMOVE_SUPPRESSION_PROCEDURE = '/panmail.v1.SuppressionService/RemoveSuppression';

    /**
     * The gateway's readiness endpoint. It is a plain HTTP route beside the
     * Connect procedures, not one of them, so it has no proto and no Connect
     * error envelope.
     */
    private const SEND_PUSH_PROCEDURE = '/panmail.v1.PushService/SendPush';
    private const VALIDATE_PUSH_PROCEDURE = '/panmail.v1.PushService/ValidatePush';
    private const GET_PUSH_MESSAGE_PROCEDURE = '/panmail.v1.PushService/GetPushMessage';
    private const SEND_WHATSAPP_PROCEDURE = '/panmail.v1.WhatsAppService/SendWhatsApp';
    private const GET_WHATSAPP_MESSAGE_PROCEDURE = '/panmail.v1.WhatsAppService/GetWhatsAppMessage';
    private const SEND_TELEGRAM_PROCEDURE = '/panmail.v1.TelegramService/SendTelegram';
    private const GET_TELEGRAM_MESSAGE_PROCEDURE = '/panmail.v1.TelegramService/GetTelegramMessage';
    private const UPLOAD_TELEGRAM_MEDIA_PROCEDURE = '/panmail.v1.TelegramService/UploadTelegramMedia';

    /**
     * The most uploadTelegramMedia() takes, in bytes: the gateway's request
     * limit, with room for the rest of the request. Give a larger file as a
     * mediaUrl instead.
     */
    public const MAX_TELEGRAM_UPLOAD = 35 << 20;

    private const REPLY_WHATSAPP_PROCEDURE = '/panmail.v1.WhatsAppService/ReplyWhatsApp';
    private const LIST_WHATSAPP_TEMPLATES_PROCEDURE = '/panmail.v1.WhatsAppService/ListWhatsAppTemplates';
    private const GET_WHATSAPP_HISTORY_PROCEDURE = '/panmail.v1.WhatsAppService/GetWhatsAppHistory';
    private const SEARCH_WHATSAPP_MESSAGES_PROCEDURE = '/panmail.v1.WhatsAppService/SearchWhatsAppMessages';
    private const UPLOAD_WHATSAPP_MEDIA_PROCEDURE = '/panmail.v1.WhatsAppService/UploadWhatsAppMedia';

    /** The most bytes uploadWhatsAppMedia() takes: the gateway's bound on the call. */
    private const MAX_WHATSAPP_UPLOAD_BYTES = 40 << 20;

    private const READY_PATH = '/readyz';

    /**
     * Bounds a readiness answer. The gateway's is a status and the names of
     * what failed, a few dozen bytes; anything near this is not it. The
     * transport bounds every body at 1 MiB, so this is checked after it, to
     * the same byte the Go client stops reading at.
     */
    private const MAX_READY_BYTES = 64 << 10;

    /**
     * Bounds a single request: a send, or one page of a provider listing.
     * Generous, because the gateway writes a message to its outbox before
     * answering and that is a disk write on a possibly busy database — but
     * finite, because a send that hangs holds whatever request is waiting on
     * it.
     */
    public const DEFAULT_TIMEOUT = 30;

    /** Bounds the message a refusal carries; see refusalOf. */
    private const MAX_ERROR_MESSAGE_BYTES = 4096;

    /** The gateway's origin with any trailing slash removed; each call appends its own procedure. */
    private readonly string $baseUrl;
    private readonly int $timeout;
    private readonly int $rateLimitRetries;
    private readonly int $transportRetries;

    /** @var array<string, string> */
    private readonly array $headers;

    /**
     * The caller's own headers, without the api key: what ready() sends.
     *
     * @var array<string, string>
     */
    private readonly array $extraHeaders;

    private readonly Transport $transport;

    /**
     * @param string $baseUrl the gateway's origin — "https://mail.example.com" —
     *                        not a path to a procedure
     * @param array{
     *     timeout?: int,
     *     rateLimitRetries?: int,
     *     transportRetries?: int,
     *     headers?: array<string, string>,
     *     transport?: Transport
     * } $options rateLimitRetries waits out up to n rate-limit refusals of a
     *            send, sleeping for the delay the gateway asks for each time.
     *            Off by default, and only ever applied to a refusal.
     *
     *            transportRetries repeats up to n times a send whose outcome is
     *            unknown — a dropped connection, a timeout, the gateway's
     *            "aborted" — but only a send carrying an idempotencyKey; without
     *            one an unknown outcome is never repeated. Each repeat waits
     *            first, from a tenth of a second doubling to two, and the
     *            timeout bounds each attempt rather than the whole. Off by
     *            default, and it relies on the gateway honouring the key: one
     *            older than idempotency keys discards the field rather than
     *            refusing it, so against such a gateway this sends duplicates.
     */
    public function __construct(string $baseUrl, string $apiKey, array $options = [])
    {
        $this->validateBaseUrl($baseUrl);
        if ($apiKey === '') {
            throw new InvalidMessageException('panmail: an api key is required');
        }

        $this->baseUrl = rtrim($baseUrl, '/');
        $this->timeout = max(1, $options['timeout'] ?? self::DEFAULT_TIMEOUT);
        $this->rateLimitRetries = max(0, $options['rateLimitRetries'] ?? 0);
        $this->transportRetries = max(0, $options['transportRetries'] ?? 0);
        $this->transport = $options['transport'] ?? new CurlTransport();

        $headers = $options['headers'] ?? [];
        // The API key header is not settable this way: it is what the $apiKey
        // argument is for, and a second source for it would only make a
        // mismatch possible.
        foreach (array_keys($headers) as $name) {
            if (strcasecmp((string) $name, self::API_KEY_HEADER) === 0) {
                unset($headers[$name]);
            }
        }
        self::validateHeaders($headers);
        $this->extraHeaders = $headers;
        $headers[self::API_KEY_HEADER] = $apiKey;
        $headers['Content-Type'] = 'application/json';
        $this->headers = $headers;
    }

    /**
     * Queues a message and returns once the gateway has it on disk.
     *
     * Returning without throwing means the gateway accepted responsibility for
     * the message, not that it has been delivered — that is reported
     * afterwards through delivery events and webhooks, keyed by
     * $result->messageId.
     *
     * It does not mean the message will be delivered. A filter rule can
     * quarantine one for review, and the gateway answers a held message with
     * the same message id and the same Status::PENDING as an accepted one, byte
     * for byte. Nothing in the response tells them apart. Subscribe to
     * TriggerEvent::MAIL_HELD if that matters, and to
     * TriggerEvent::MAIL_EXPIRED, which is a held message reaching its
     * retention deadline unreviewed.
     *
     * @throws InvalidMessageException a message refused before it was sent
     * @throws RateLimitedException    over the tenant's send rate; safe to repeat
     * @throws BacklogFullException    the queue is too deep; repeating makes it worse
     * @throws IdempotencyKeyConflictException the idempotency key was used for a different message
     * @throws AuthException           the key was missing, rejected, or lacks email:send
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete
     */
    public function send(Message $message): Result
    {
        try {
            $body = json_encode($message->toArray(), JSON_THROW_ON_ERROR | JSON_UNESCAPED_SLASHES);
        } catch (JsonException $e) {
            // Left alone this escapes as a bare JsonException, which is not a
            // PanmailException and so slips past every catch a caller wrote
            // from the list above.
            throw new InvalidMessageException(
                'panmail: the message could not be encoded as json: ' . $e->getMessage(),
                0,
                $e
            );
        }

        $keyed = $message->idempotencyKey !== '';
        $rateRetries = 0;
        $outcomeRetries = 0;
        for (;;) {
            try {
                $decoded = $this->exchange(self::SEND_PROCEDURE, $body, $this->classifySend(...), 'a send result');

                return new Result(
                    messageId: self::text($decoded['messageId'] ?? ''),
                    status: self::text($decoded['status'] ?? ''),
                );
            } catch (RateLimitedException $refusal) {
                if ($rateRetries >= $this->rateLimitRetries || $refusal->retryAfter <= 0) {
                    throw $refusal;
                }
                $rateRetries++;
                sleep($refusal->retryAfter);
            } catch (UnknownOutcome $unknown) {
                // Only with a key: the gateway answers a repeated key with the
                // message it already accepted, so this asks what happened
                // rather than sending again.
                if (!$keyed || $outcomeRetries >= $this->transportRetries) {
                    throw $unknown->error;
                }
                usleep(self::transportBackoffMicros($outcomeRetries));
                $outcomeRetries++;
            }
        }
    }

    /**
     * Queues a push and returns once the gateway has it stored, with one
     * delivery per target. Each delivery starts PushOutcome::QUEUED — or
     * INVALID_TOKEN, for a token the gateway already knows is dead — and what
     * became of it arrives later through the PUSH_* webhooks.
     *
     * The key needs the push:send scope. A push whose outcome is unknown is
     * asked again only with the transportRetries option; every push carries a
     * key, so the repeat finds the first one rather than sending a second.
     *
     * @throws InvalidMessageException         what the gateway would refuse, or a push that cannot be encoded
     * @throws IdempotencyKeyConflictException the key was used for a different push
     * @throws AuthException                   the key was missing, rejected, or lacks push:send
     * @throws ApiException                    any other refusal; failed_precondition here is the gateway
     *                                         unable to read the provider's credentials, not a suppression
     * @throws TransportException              the request did not complete
     */
    public function sendPush(Push $push): PushResult
    {
        $body = self::encodeRequest($push->toArray(), 'the push');

        $retries = 0;
        for (;;) {
            try {
                $decoded = $this->exchange(self::SEND_PUSH_PROCEDURE, $body, $this->classifyPush(...), 'a push result');

                return new PushResult(
                    messageId: self::text($decoded['messageId'] ?? ''),
                    deliveries: self::pushDeliveries($decoded['deliveries'] ?? []),
                    duplicate: ($decoded['duplicate'] ?? false) === true,
                );
            } catch (UnknownOutcome $unknown) {
                if ($retries >= $this->transportRetries) {
                    throw $unknown->error;
                }
                usleep(self::transportBackoffMicros($retries));
                $retries++;
            }
        }
    }

    /**
     * Asks FCM to check a push without delivering it (FCM's validate_only),
     * and returns each target's outcome: an accepted one would have gone, a
     * failed one carries FCM's errorCode. Nothing is stored and the key is
     * ignored, except that tokens FCM reports as dead are recorded as dead, as
     * a real send would. The key needs the push:send scope.
     *
     * The push is checked here as sendPush() checks it, so it needs an
     * idempotency key even though the gateway ignores it. Validating changes no
     * delivery, so an unknown outcome is asked again with the transportRetries
     * option.
     *
     * @return list<PushDelivery>
     *
     * @throws InvalidMessageException what the gateway would refuse, or a push that cannot be encoded
     * @throws AuthException           the key was missing, rejected, or lacks push:send
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete
     */
    public function validatePush(Push $push): array
    {
        $body = self::encodeRequest(['push' => $push->toArray()], 'the push');

        $retries = 0;
        for (;;) {
            try {
                $decoded = $this->exchange(
                    self::VALIDATE_PUSH_PROCEDURE,
                    $body,
                    $this->classifyPush(...),
                    'a push validation'
                );

                return self::pushDeliveries($decoded['deliveries'] ?? []);
            } catch (UnknownOutcome $unknown) {
                if ($retries >= $this->transportRetries) {
                    throw $unknown->error;
                }
                usleep(self::transportBackoffMicros($retries));
                $retries++;
            }
        }
    }

    /**
     * Reads a push back: its deliveries as they stand now. The key needs the
     * push:read scope. Nothing is retried; reading changes nothing.
     *
     * @throws InvalidMessageException no message id
     * @throws AuthException           the key was missing, rejected, or lacks push:read
     * @throws ApiException            any other refusal; an unknown id is not_found
     * @throws TransportException      the request did not complete, or the answer held no push
     */
    public function pushMessage(string $messageId): PushMessage
    {
        if ($messageId === '') {
            throw new InvalidMessageException('panmail: a push message id is required');
        }
        $body = self::encodeRequest(['id' => $messageId], 'the push message id');
        $decoded = $this->post(self::GET_PUSH_MESSAGE_PROCEDURE, $body, $this->classify(...), 'a push message');

        $m = $decoded['message'] ?? null;
        if (!is_array($m)) {
            throw new TransportException('panmail: the gateway answered without the push');
        }
        $metadata = [];
        $raw = $m['metadata'] ?? [];
        foreach (is_array($raw) ? $raw : [] as $key => $value) {
            $metadata[(string) $key] = self::text($value);
        }

        return new PushMessage(
            id: self::text($m['id'] ?? ''),
            providerId: self::text($m['providerId'] ?? ''),
            idempotencyKey: self::text($m['idempotencyKey'] ?? ''),
            recipientId: self::text($m['recipientId'] ?? ''),
            metadata: $metadata,
            createdAt: self::timestamp($m['createdAt'] ?? null),
            deliveries: self::pushDeliveries($m['deliveries'] ?? []),
        );
    }

    /**
     * The part of each PushDelivery this client reads. Its targetKind is not
     * kept: targetDisplay says which target it is.
     *
     * @return list<PushDelivery>
     */
    private static function pushDeliveries(mixed $listed): array
    {
        $out = [];
        foreach (is_array($listed) ? $listed : [] as $d) {
            if (!is_array($d)) {
                continue;
            }
            // protobuf JSON leaves a zero value out, so no platform or
            // outcome is UNSPECIFIED; a number the enum has no name for keeps
            // its decimal spelling.
            $platform = self::text($d['platform'] ?? '');
            $outcome = self::text($d['outcome'] ?? '');
            $out[] = new PushDelivery(
                id: self::text($d['id'] ?? ''),
                messageId: self::text($d['messageId'] ?? ''),
                providerId: self::text($d['providerId'] ?? ''),
                targetDisplay: self::text($d['targetDisplay'] ?? ''),
                platform: $platform === '' ? PushPlatform::UNSPECIFIED : $platform,
                recipientId: self::text($d['recipientId'] ?? ''),
                outcome: $outcome === '' ? PushOutcome::UNSPECIFIED : $outcome,
                attempts: (int) self::text($d['attempts'] ?? 0),
                nextAttemptAt: self::timestamp($d['nextAttemptAt'] ?? null),
                errorCode: self::text($d['errorCode'] ?? ''),
                errorMessage: self::text($d['errorMessage'] ?? ''),
                httpStatus: (int) self::text($d['httpStatus'] ?? 0),
                fcmMessageId: self::text($d['fcmMessageId'] ?? ''),
                skippedKnownInvalid: ($d['skippedKnownInvalid'] ?? false) === true,
                createdAt: self::timestamp($d['createdAt'] ?? null),
                updatedAt: self::timestamp($d['updatedAt'] ?? null),
                responses: self::providerResponses($d['responses'] ?? []),
            );
        }

        return $out;
    }

    /**
     * Queues a WhatsApp template send and returns once the gateway has it
     * stored. A direct send's deliveries start WhatsAppOutcome::QUEUED; a bulk
     * send is one Qontak broadcast, whose progress is the message's bulkState.
     * What became of each number arrives later through the WHATSAPP_* webhooks.
     *
     * The key needs the whatsapp:send scope. A send whose outcome is unknown is
     * asked again only with the transportRetries option; every send carries a
     * key, so the repeat finds the first one rather than sending a second.
     *
     * @throws InvalidMessageException         what the gateway would refuse, or a send that cannot be encoded
     * @throws IdempotencyKeyConflictException the key was used for a different send
     * @throws AuthException                   the key was missing, rejected, or lacks whatsapp:send
     * @throws ApiException                    any other refusal; nothing here is a suppressed recipient,
     *                                         so a failed_precondition is never read as one
     * @throws TransportException              the request did not complete, or the answer held no send
     */
    public function sendWhatsApp(WhatsApp $send): WhatsAppResult
    {
        $body = self::encodeRequest($send->toArray(), 'the WhatsApp send');

        $retries = 0;
        for (;;) {
            try {
                $decoded = $this->exchange(
                    self::SEND_WHATSAPP_PROCEDURE,
                    $body,
                    $this->classifyWhatsApp(...),
                    'a WhatsApp send result'
                );
                $m = $decoded['message'] ?? null;
                if (!is_array($m)) {
                    throw new TransportException('panmail: the gateway answered without the WhatsApp send');
                }

                return new WhatsAppResult(
                    message: self::whatsAppMessageOf($m),
                    duplicate: ($decoded['duplicate'] ?? false) === true,
                );
            } catch (UnknownOutcome $unknown) {
                if ($retries >= $this->transportRetries) {
                    throw $unknown->error;
                }
                usleep(self::transportBackoffMicros($retries));
                $retries++;
            }
        }
    }

    /**
     * Reads a WhatsApp send back: its deliveries as they stand now. The key
     * needs the whatsapp:read scope. Nothing is retried; reading changes
     * nothing.
     *
     * @throws InvalidMessageException no message id
     * @throws AuthException           the key was missing, rejected, or lacks whatsapp:read
     * @throws ApiException            any other refusal; an unknown id is not_found
     * @throws TransportException      the request did not complete, or the answer held no send
     */
    public function whatsAppMessage(string $messageId): WhatsAppMessage
    {
        if ($messageId === '') {
            throw new InvalidMessageException('panmail: a WhatsApp message id is required');
        }
        $body = self::encodeRequest(['id' => $messageId], 'the WhatsApp message id');
        $decoded = $this->post(self::GET_WHATSAPP_MESSAGE_PROCEDURE, $body, $this->classify(...), 'a WhatsApp send');

        $m = $decoded['message'] ?? null;
        if (!is_array($m)) {
            throw new TransportException('panmail: the gateway answered without the WhatsApp send');
        }

        return self::whatsAppMessageOf($m);
    }

    /**
     * Sends a free message into a conversation, through whichever provider
     * the conversation came in on. The key needs the whatsapp:send scope.
     *
     * A reply carries no idempotency key, so it is never asked again, even
     * with the transportRetries option: a repeat could reach the customer
     * twice.
     *
     * @throws InvalidMessageException what the gateway would refuse
     * @throws AuthException           the key was missing, rejected, or lacks whatsapp:send
     * @throws WhatsAppWindowClosedException the customer last wrote more than 24 hours ago:
     *                                       send an approved template with sendWhatsApp() instead
     * @throws ApiException            any other refusal; an unknown conversation is not_found
     * @throws TransportException      the request did not complete, or the answer held no message
     */
    public function replyWhatsApp(WhatsAppReply $reply): WhatsAppChatMessage
    {
        $body = self::encodeRequest($reply->toArray(), 'the WhatsApp reply');
        $decoded = $this->post(self::REPLY_WHATSAPP_PROCEDURE, $body, $this->classifyReply(...), 'a WhatsApp reply');

        $m = $decoded['message'] ?? null;
        if (!is_array($m)) {
            throw new TransportException('panmail: the gateway answered without the WhatsApp reply');
        }

        return self::chatMessageOf($m);
    }

    /**
     * Lists a provider's templates as the gateway last copied them from the
     * provider's API, approved or not; a template made since is there once
     * someone syncs in the console. The key needs the whatsapp:read scope.
     * Nothing is retried; reading changes nothing.
     *
     * @return list<WhatsAppTemplate>
     *
     * @throws InvalidMessageException no provider id
     * @throws AuthException           the key was missing, rejected, or lacks whatsapp:read
     * @throws ApiException            any other refusal; an unknown provider is not_found
     * @throws TransportException      the request did not complete
     */
    public function whatsAppTemplates(string $providerId): array
    {
        if ($providerId === '') {
            throw new InvalidMessageException('panmail: a WhatsApp provider id is required');
        }
        $body = self::encodeRequest(['providerId' => $providerId], 'the WhatsApp provider id');
        $decoded = $this->post(self::LIST_WHATSAPP_TEMPLATES_PROCEDURE, $body, $this->classify(...), 'a template list');

        $out = [];
        $listed = $decoded['templates'] ?? [];
        foreach (is_array($listed) ? $listed : [] as $t) {
            if (!is_array($t)) {
                continue;
            }
            $out[] = new WhatsAppTemplate(
                id: self::text($t['id'] ?? ''),
                providerId: self::text($t['providerId'] ?? ''),
                name: self::text($t['name'] ?? ''),
                language: self::text($t['language'] ?? ''),
                category: self::text($t['category'] ?? ''),
                status: self::text($t['status'] ?? ''),
                body: self::text($t['body'] ?? ''),
                headerJson: self::text($t['headerJson'] ?? ''),
                footer: self::text($t['footer'] ?? ''),
                buttonsJson: self::text($t['buttonsJson'] ?? ''),
                variables: (int) self::text($t['variables'] ?? 0),
                updatedAt: self::timestamp($t['updatedAt'] ?? null),
            );
        }

        return $out;
    }

    /**
     * Reads everything said to and by one customer number — template sends
     * with their statuses and failure reasons, the customer's messages and
     * your replies — including after the 24-hour window closed. Each
     * conversation says whether its window is open, and until when. The key
     * needs the whatsapp:read scope. Nothing is retried; reading changes
     * nothing.
     *
     * @param string $providerId one of your numbers; '' is all of them
     * @param string $query      keeps only the messages whose text or template name holds these words
     *
     * @throws InvalidMessageException no number
     * @throws AuthException           the key was missing, rejected, or lacks whatsapp:read
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete
     */
    public function whatsAppHistory(string $number, string $providerId = '', string $query = ''): WhatsAppHistory
    {
        $number = trim($number);
        if ($number === '') {
            throw new InvalidMessageException("panmail: a WhatsApp history needs the customer's number");
        }
        $request = ['number' => $number];
        if ($providerId !== '') {
            $request['providerId'] = $providerId;
        }
        if (trim($query) !== '') {
            $request['query'] = trim($query);
        }
        $body = self::encodeRequest($request, 'the WhatsApp history request');
        $decoded = $this->post(self::GET_WHATSAPP_HISTORY_PROCEDURE, $body, $this->classify(...), 'a WhatsApp history');

        $conversations = [];
        $listed = $decoded['conversations'] ?? [];
        foreach (is_array($listed) ? $listed : [] as $c) {
            if (is_array($c)) {
                $conversations[] = self::conversationOf($c);
            }
        }
        $items = [];
        $listed = $decoded['items'] ?? [];
        foreach (is_array($listed) ? $listed : [] as $i) {
            if (!is_array($i)) {
                continue;
            }
            $direction = self::text($i['direction'] ?? '');
            $outcome = self::text($i['outcome'] ?? '');
            $status = self::text($i['status'] ?? '');
            $items[] = new WhatsAppHistoryItem(
                id: self::text($i['id'] ?? ''),
                providerId: self::text($i['providerId'] ?? ''),
                conversationId: self::text($i['conversationId'] ?? ''),
                messageId: self::text($i['messageId'] ?? ''),
                direction: $direction === '' ? WhatsAppDirection::UNSPECIFIED : $direction,
                type: self::text($i['type'] ?? ''),
                text: self::text($i['text'] ?? ''),
                mediaUrl: self::text($i['mediaUrl'] ?? ''),
                templateName: self::text($i['templateName'] ?? ''),
                outcome: $outcome === '' ? WhatsAppOutcome::UNSPECIFIED : $outcome,
                status: $status === '' ? WhatsAppStatus::UNSPECIFIED : $status,
                errorMessage: self::text($i['errorMessage'] ?? ''),
                createdAt: self::timestamp($i['createdAt'] ?? null),
            );
        }

        return new WhatsAppHistory(
            number: self::text($decoded['number'] ?? ''),
            customerName: self::text($decoded['customerName'] ?? ''),
            conversations: $conversations,
            items: $items,
        );
    }

    /**
     * Finds chat messages by their words, or by part of a customer's name or
     * number, newest first. The key needs the whatsapp:read scope.
     *
     * @param string $query      2 to 100 bytes
     * @param string $providerId one of your numbers; '' searches all of them
     * @param int    $limit      1 to 100; 0 means 50
     *
     * @return list<WhatsAppSearchHit>
     *
     * @throws InvalidMessageException a query or limit out of bounds
     * @throws AuthException           the key was missing, rejected, or lacks whatsapp:read
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete
     */
    public function searchWhatsAppMessages(string $query, string $providerId = '', int $limit = 0): array
    {
        $query = trim($query);
        $length = strlen($query);
        if ($length < 2 || $length > 100) {
            throw new InvalidMessageException("panmail: a WhatsApp search is 2 to 100 bytes, not $length");
        }
        if ($limit < 0 || $limit > 100) {
            throw new InvalidMessageException("panmail: a WhatsApp search returns 1 to 100 hits, not $limit");
        }
        $request = ['query' => $query];
        if ($providerId !== '') {
            $request['providerId'] = $providerId;
        }
        if ($limit > 0) {
            $request['pageSize'] = $limit;
        }
        $body = self::encodeRequest($request, 'the WhatsApp search');
        $decoded = $this->post(self::SEARCH_WHATSAPP_MESSAGES_PROCEDURE, $body, $this->classify(...), 'a WhatsApp search');

        $out = [];
        $listed = $decoded['hits'] ?? [];
        foreach (is_array($listed) ? $listed : [] as $h) {
            if (!is_array($h) || !is_array($h['message'] ?? null)) {
                continue;
            }
            $conversation = $h['conversation'] ?? [];
            $out[] = new WhatsAppSearchHit(
                message: self::chatMessageOf($h['message']),
                conversation: self::conversationOf(is_array($conversation) ? $conversation : []),
            );
        }

        return $out;
    }

    /**
     * Puts a file on the provider's own storage and returns the URL to send
     * as a media reply's mediaUrl or a template's media header. Only Qontak
     * keeps files; for Meta and Twilio, which fetch a link themselves, the
     * gateway refuses with failed_precondition. A send or reply through Qontak
     * with any https link is uploaded the same way by the gateway, so this is
     * for a file you hold rather than host. The file is at most 40 MiB. The
     * key needs the whatsapp:send scope. It is never asked again.
     *
     * @throws InvalidMessageException no provider, file name or content, or a file over 40 MiB
     * @throws AuthException           the key was missing, rejected, or lacks whatsapp:send
     * @throws ApiException            any other refusal; a provider that keeps no files is failed_precondition
     * @throws TransportException      the request did not complete, or the answer held no URL
     */
    public function uploadWhatsAppMedia(string $providerId, string $fileName, string $content): string
    {
        if ($providerId === '') {
            throw new InvalidMessageException('panmail: a WhatsApp provider id is required');
        }
        $fileName = trim($fileName);
        if ($fileName === '') {
            throw new InvalidMessageException('panmail: a WhatsApp upload needs a file name');
        }
        $size = strlen($content);
        if ($size === 0) {
            throw new InvalidMessageException("panmail: a WhatsApp upload needs the file's content");
        }
        if ($size > self::MAX_WHATSAPP_UPLOAD_BYTES) {
            throw new InvalidMessageException(
                'panmail: a WhatsApp upload is at most ' . self::MAX_WHATSAPP_UPLOAD_BYTES . " bytes, not $size"
            );
        }
        $body = self::encodeRequest(
            ['providerId' => $providerId, 'fileName' => $fileName, 'content' => base64_encode($content)],
            'the WhatsApp upload'
        );
        $decoded = $this->post(self::UPLOAD_WHATSAPP_MEDIA_PROCEDURE, $body, $this->classify(...), 'a WhatsApp upload');

        $url = self::text($decoded['url'] ?? '');
        if ($url === '') {
            throw new TransportException("panmail: the gateway answered without the uploaded file's URL");
        }

        return $url;
    }

    /**
     * A reply's refusal: a closed 24-hour window has its own class. The
     * gateway gives it failed_precondition and a message naming the 24 hours;
     * the code alone is not enough, since a disabled provider shares it.
     */
    private function classifyReply(Response $response): ApiException
    {
        [$code, $message] = self::refusalOf($response);
        if ($code === 'failed_precondition' && (str_contains($message, '24 hour') || str_contains($message, '24-hour'))) {
            return new WhatsAppWindowClosedException(
                "panmail: the WhatsApp 24-hour window is closed; send an approved template instead: $message",
                $code,
                $response->status
            );
        }

        return self::classifyCode($code, $message, $response->status);
    }

    /**
     * A WhatsAppChatMessage from protobuf JSON.
     *
     * @param array<mixed> $m
     */
    private static function chatMessageOf(array $m): WhatsAppChatMessage
    {
        $direction = self::text($m['direction'] ?? '');
        $status = self::text($m['status'] ?? '');

        return new WhatsAppChatMessage(
            id: self::text($m['id'] ?? ''),
            conversationId: self::text($m['conversationId'] ?? ''),
            direction: $direction === '' ? WhatsAppDirection::UNSPECIFIED : $direction,
            senderName: self::text($m['senderName'] ?? ''),
            type: self::text($m['type'] ?? ''),
            text: self::text($m['text'] ?? ''),
            mediaUrl: self::text($m['mediaUrl'] ?? ''),
            status: $status === '' ? WhatsAppStatus::UNSPECIFIED : $status,
            errorMessage: self::text($m['errorMessage'] ?? ''),
            createdAt: self::timestamp($m['createdAt'] ?? null),
        );
    }

    /**
     * A WhatsAppConversation from protobuf JSON.
     *
     * @param array<mixed> $c
     */
    private static function conversationOf(array $c): WhatsAppConversation
    {
        return new WhatsAppConversation(
            id: self::text($c['id'] ?? ''),
            providerId: self::text($c['providerId'] ?? ''),
            roomId: self::text($c['roomId'] ?? ''),
            customerNumber: self::text($c['customerNumber'] ?? ''),
            customerName: self::text($c['customerName'] ?? ''),
            lastInboundAt: self::timestamp($c['lastInboundAt'] ?? null),
            lastMessageAt: self::timestamp($c['lastMessageAt'] ?? null),
            lastPreview: self::text($c['lastPreview'] ?? ''),
            unread: (int) self::text($c['unread'] ?? 0),
            windowOpen: ($c['windowOpen'] ?? false) === true,
            windowClosesAt: self::timestamp($c['windowClosesAt'] ?? null),
        );
    }

    /**
     * A WhatsAppMessage from protobuf JSON, which leaves a zero value out.
     *
     * @param array<mixed> $m
     */
    private static function whatsAppMessageOf(array $m): WhatsAppMessage
    {
        $metadata = [];
        $raw = $m['metadata'] ?? [];
        foreach (is_array($raw) ? $raw : [] as $key => $value) {
            $metadata[(string) $key] = self::text($value);
        }
        $deliveries = [];
        $listed = $m['deliveries'] ?? [];
        foreach (is_array($listed) ? $listed : [] as $d) {
            if (!is_array($d)) {
                continue;
            }
            $outcome = self::text($d['outcome'] ?? '');
            $status = self::text($d['status'] ?? '');
            $deliveries[] = new WhatsAppDelivery(
                id: self::text($d['id'] ?? ''),
                messageId: self::text($d['messageId'] ?? ''),
                providerId: self::text($d['providerId'] ?? ''),
                toNumber: self::text($d['toNumber'] ?? ''),
                toName: self::text($d['toName'] ?? ''),
                outcome: $outcome === '' ? WhatsAppOutcome::UNSPECIFIED : $outcome,
                status: $status === '' ? WhatsAppStatus::UNSPECIFIED : $status,
                statusAt: self::timestamp($d['statusAt'] ?? null),
                attempts: (int) self::text($d['attempts'] ?? 0),
                nextAttemptAt: self::timestamp($d['nextAttemptAt'] ?? null),
                broadcastId: self::text($d['broadcastId'] ?? ''),
                whatsappMessageId: self::text($d['whatsappMessageId'] ?? ''),
                httpStatus: (int) self::text($d['httpStatus'] ?? 0),
                errorMessage: self::text($d['errorMessage'] ?? ''),
                createdAt: self::timestamp($d['createdAt'] ?? null),
                updatedAt: self::timestamp($d['updatedAt'] ?? null),
                responses: self::providerResponses($d['responses'] ?? []),
            );
        }
        $mode = self::text($m['mode'] ?? '');
        $bulk = self::text($m['bulkState'] ?? '');

        return new WhatsAppMessage(
            id: self::text($m['id'] ?? ''),
            providerId: self::text($m['providerId'] ?? ''),
            idempotencyKey: self::text($m['idempotencyKey'] ?? ''),
            name: self::text($m['name'] ?? ''),
            mode: $mode === '' ? WhatsAppMode::UNSPECIFIED : $mode,
            templateId: self::text($m['templateId'] ?? ''),
            templateName: self::text($m['templateName'] ?? ''),
            language: self::text($m['language'] ?? ''),
            recipients: (int) self::text($m['recipients'] ?? 0),
            broadcastId: self::text($m['broadcastId'] ?? ''),
            bulkState: $bulk === '' ? 'WHATS_APP_BULK_STATE_UNSPECIFIED' : $bulk,
            bulkError: self::text($m['bulkError'] ?? ''),
            sendAt: self::timestamp($m['sendAt'] ?? null),
            metadata: $metadata,
            createdAt: self::timestamp($m['createdAt'] ?? null),
            deliveries: $deliveries,
            responses: self::providerResponses($m['responses'] ?? []),
        );
    }

    /**
     * Queues a Telegram message and returns once the gateway has it stored.
     * Every delivery starts TelegramOutcome::QUEUED; what became of each chat
     * arrives later through the TELEGRAM_SENT and TELEGRAM_FAILED webhooks.
     *
     * The key needs the telegram:send scope. A send whose outcome is unknown
     * is asked again only with the transportRetries option; every send carries
     * a key, so the repeat finds the first one rather than sending a second.
     *
     * @throws InvalidMessageException         what the gateway would refuse, or a send that cannot be encoded
     * @throws IdempotencyKeyConflictException the key was used for a different send
     * @throws AuthException                   the key was missing, rejected, or lacks telegram:send
     * @throws ApiException                    any other refusal; nothing here is a suppressed recipient,
     *                                         so a failed_precondition is never read as one
     * @throws TransportException              the request did not complete, or the answer held no send
     */
    public function sendTelegram(Telegram $send): TelegramResult
    {
        $body = self::encodeRequest($send->toArray(), 'the Telegram send');

        $retries = 0;
        for (;;) {
            try {
                $decoded = $this->exchange(
                    self::SEND_TELEGRAM_PROCEDURE,
                    $body,
                    $this->classifyTelegram(...),
                    'a Telegram send result'
                );
                $m = $decoded['message'] ?? null;
                if (!is_array($m)) {
                    throw new TransportException('panmail: the gateway answered without the Telegram send');
                }

                return new TelegramResult(
                    message: self::telegramMessageOf($m),
                    duplicate: ($decoded['duplicate'] ?? false) === true,
                );
            } catch (UnknownOutcome $unknown) {
                if ($retries >= $this->transportRetries) {
                    throw $unknown->error;
                }
                usleep(self::transportBackoffMicros($retries));
                $retries++;
            }
        }
    }

    /**
     * Reads a Telegram send back: its deliveries as they stand now. The key
     * needs the telegram:read scope. Nothing is retried; reading changes
     * nothing.
     *
     * @throws InvalidMessageException no message id
     * @throws AuthException           the key was missing, rejected, or lacks telegram:read
     * @throws ApiException            any other refusal; an unknown id is not_found
     * @throws TransportException      the request did not complete, or the answer held no send
     */
    public function telegramMessage(string $messageId): TelegramMessage
    {
        if ($messageId === '') {
            throw new InvalidMessageException('panmail: a Telegram message id is required');
        }
        $body = self::encodeRequest(['id' => $messageId], 'the Telegram message id');
        $decoded = $this->post(self::GET_TELEGRAM_MESSAGE_PROCEDURE, $body, $this->classify(...), 'a Telegram send');

        $m = $decoded['message'] ?? null;
        if (!is_array($m)) {
            throw new TransportException('panmail: the gateway answered without the Telegram send');
        }

        return self::telegramMessageOf($m);
    }

    /**
     * Stores a file with the gateway for a bot, to send by the returned id:
     * the file goes to Telegram once, however many chats the send has.
     * $contentType may be empty; the gateway reads it from $fileName.
     * $content is at most MAX_TELEGRAM_UPLOAD bytes, and a photo at most 10 MB.
     *
     * The key needs the telegram:send scope. Nothing is retried: a repeat
     * after an unknown outcome would store the file twice.
     *
     * @throws InvalidMessageException what the gateway would refuse
     * @throws AuthException           the key was missing, rejected, or lacks telegram:send
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete, or the answer held no id
     */
    public function uploadTelegramMedia(string $botId, string $fileName, string $content, string $contentType = ''): TelegramMedia
    {
        if ($botId === '') {
            throw new InvalidMessageException('panmail: a Telegram upload needs a bot id');
        }
        if ($fileName === '') {
            throw new InvalidMessageException('panmail: a Telegram upload needs a file name');
        }
        if ($content === '') {
            throw new InvalidMessageException("panmail: a Telegram upload needs the file's content");
        }
        if (strlen($content) > self::MAX_TELEGRAM_UPLOAD) {
            throw new InvalidMessageException(
                'panmail: the file is ' . strlen($content) . ' bytes; an upload takes at most '
                . self::MAX_TELEGRAM_UPLOAD . ', send a mediaUrl instead'
            );
        }
        $request = ['botId' => $botId, 'fileName' => $fileName];
        if ($contentType !== '') {
            $request['contentType'] = $contentType;
        }
        // protobuf JSON's bytes are base64.
        $request['content'] = base64_encode($content);
        $body = self::encodeRequest($request, 'the Telegram upload');
        $decoded = $this->post(self::UPLOAD_TELEGRAM_MEDIA_PROCEDURE, $body, $this->classify(...), 'a Telegram upload');

        $id = self::text($decoded['mediaId'] ?? '');
        if ($id === '') {
            throw new TransportException("panmail: the gateway answered without the uploaded file's id");
        }

        return new TelegramMedia(id: $id, size: (int) self::text($decoded['size'] ?? 0));
    }

    /**
     * A TelegramMessage from protobuf JSON, which leaves a zero value out and
     * spells an int64 as a string.
     *
     * @param array<mixed> $m
     */
    private static function telegramMessageOf(array $m): TelegramMessage
    {
        $metadata = [];
        $raw = $m['metadata'] ?? [];
        foreach (is_array($raw) ? $raw : [] as $key => $value) {
            $metadata[(string) $key] = self::text($value);
        }
        $deliveries = [];
        $listed = $m['deliveries'] ?? [];
        foreach (is_array($listed) ? $listed : [] as $d) {
            if (!is_array($d)) {
                continue;
            }
            $outcome = self::text($d['outcome'] ?? '');
            $failure = self::text($d['failure'] ?? '');
            $deliveries[] = new TelegramDelivery(
                id: self::text($d['id'] ?? ''),
                messageId: self::text($d['messageId'] ?? ''),
                botId: self::text($d['botId'] ?? ''),
                chatId: self::text($d['chatId'] ?? ''),
                chatName: self::text($d['chatName'] ?? ''),
                outcome: $outcome === '' ? TelegramOutcome::UNSPECIFIED : $outcome,
                failure: $failure === '' ? TelegramFailure::UNSPECIFIED : $failure,
                attempts: (int) self::text($d['attempts'] ?? 0),
                nextAttemptAt: self::timestamp($d['nextAttemptAt'] ?? null),
                telegramMessageId: (int) self::text($d['telegramMessageId'] ?? 0),
                httpStatus: (int) self::text($d['httpStatus'] ?? 0),
                errorMessage: self::text($d['errorMessage'] ?? ''),
                sentAt: self::timestamp($d['sentAt'] ?? null),
                createdAt: self::timestamp($d['createdAt'] ?? null),
                updatedAt: self::timestamp($d['updatedAt'] ?? null),
                responses: self::providerResponses($d['responses'] ?? []),
            );
        }
        $content = is_array($m['content'] ?? null) ? $m['content'] : [];
        $type = self::text($content['type'] ?? '');
        $parseMode = self::text($content['parseMode'] ?? '');

        return new TelegramMessage(
            id: self::text($m['id'] ?? ''),
            botId: self::text($m['botId'] ?? ''),
            idempotencyKey: self::text($m['idempotencyKey'] ?? ''),
            name: self::text($m['name'] ?? ''),
            type: $type === '' ? TelegramMediaType::UNSPECIFIED : $type,
            text: self::text($content['text'] ?? ''),
            parseMode: $parseMode === '' ? TelegramParseMode::PLAIN : $parseMode,
            mediaId: self::text($content['mediaId'] ?? ''),
            mediaUrl: self::text($content['mediaUrl'] ?? ''),
            fileName: self::text($m['fileName'] ?? ''),
            recipients: (int) self::text($m['recipients'] ?? 0),
            metadata: $metadata,
            createdAt: self::timestamp($m['createdAt'] ?? null),
            deliveries: $deliveries,
        );
    }

    /**
     * The wait before the nth repeat of a keyed send whose outcome was
     * unknown: a tenth of a second, doubling, at most two. Short, because the
     * repeat is a question rather than a second attempt at load.
     */
    private static function transportBackoffMicros(int $retried): int
    {
        return min(100_000 << min($retried, 5), 2_000_000);
    }

    /**
     * Every provider in the key's tenant, newest first: the ids a Message's
     * providerId takes, and the From addresses each will send as.
     *
     * The key needs the providers:read scope, which no key has by default. One
     * minted for sending holds email:send alone and is refused with an
     * AuthException naming the scope. Granting it to a sending key lets that
     * key read every provider's configuration from the gateway, credentials
     * excepted; if provider ids are only needed while an application is set
     * up, a second key for that job keeps the sending key as narrow as it was.
     *
     *     $ses = $client->listProviders(type: ProviderType::SES);
     *
     * It is one call because providers are configuration rather than a feed:
     * the gateway is asked for pages and they are joined here. It pages by
     * offset, so a provider created meanwhile can arrive twice — it is returned
     * once — and one deleted meanwhile can push another across a page boundary
     * and out of the list. Both need the list to span pages and to change while
     * it is read.
     *
     * Nothing is retried, and rateLimitRetries does not apply: the gateway
     * limits how fast a tenant sends, not how often it reads. Listing changes
     * nothing, so any exception is safe to repeat by calling again.
     *
     * The timeout option bounds each page rather than the listing, so one that
     * spans pages can take a multiple of it; the page limit is what bounds the
     * whole.
     *
     * @param string $name keeps providers whose name contains it, ignoring
     *                     case: "prod" matches "Production" and "eu-prod". A
     *                     search, not a lookup — to find one provider by name,
     *                     compare the names that come back. The gateway matches
     *                     it with SQL LIKE and does not escape it, so % and _
     *                     in it are wildcards.
     * @param string $type keeps providers of one kind, a ProviderType constant.
     *                     Empty, or ProviderType::UNSPECIFIED, is every kind.
     *
     * @return list<Provider>
     *
     * @throws InvalidMessageException the name could not be encoded as json
     * @throws AuthException           the key was missing, rejected, or lacks providers:read
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete, or the gateway would not stop paging
     */
    public function listProviders(string $name = '', string $type = ''): array
    {
        if ($type === ProviderType::UNSPECIFIED) {
            $type = '';
        }

        // An empty filter is left out rather than sent as "": the gateway
        // decodes an enum name it does not know as no filter, and "" is one.
        $request = ['pageSize' => self::PROVIDER_PAGE_SIZE];
        if ($name !== '') {
            $request['name'] = $name;
        }
        if ($type !== '') {
            $request['type'] = $type;
        }

        $providers = [];
        $seen = [];
        $followed = [];

        for ($page = 0; $page < self::MAX_PROVIDER_PAGES; $page++) {
            $body = self::encodeRequest($request, 'the name filter');

            $decoded = $this->post(
                self::LIST_PROVIDERS_PROCEDURE,
                $body,
                $this->classify(...),
                'a page of providers'
            );

            $listed = $decoded['providers'] ?? [];
            foreach (is_array($listed) ? $listed : [] as $item) {
                if (!is_array($item)) {
                    continue;
                }
                $provider = self::provider($item);

                if (isset($seen[$provider->id])) {
                    continue;
                }
                $seen[$provider->id] = true;

                // Checked again here because the gateway ignores a type name
                // it does not recognise rather than refusing it: a misspelt
                // filter comes back as every provider, and has to be told
                // apart from one that matched them all.
                if ($type !== '' && $provider->type !== $type) {
                    continue;
                }

                $providers[] = $provider;
            }

            $token = self::text($decoded['nextPageToken'] ?? '');
            if ($token === '') {
                return $providers;
            }
            if (isset($followed[$token])) {
                throw self::repeatedToken($token);
            }
            $followed[$token] = true;
            $request['pageToken'] = $token;
        }

        throw new TransportException(
            'panmail: the gateway was still paging after ' . self::MAX_PROVIDER_PAGES . ' pages of '
            . self::PROVIDER_PAGE_SIZE . ' providers; narrow the list with a name or type filter'
        );
    }

    /**
     * What has happened to a message so far, oldest first: every event the
     * gateway has recorded for it, for every recipient.
     *
     * The key needs the events:read scope, which no key has by default. One
     * minted for sending holds email:send alone and is refused with an
     * AuthException naming the scope. events:read lets a key read every
     * message's delivery history in the tenant — recipients included — so a
     * second key for the job that needs it keeps the sending key as narrow as
     * it was.
     *
     *     foreach ($client->messageEvents($result->messageId) as $event) {
     *         echo "{$event->recipient} {$event->type}", PHP_EOL;
     *     }
     *
     * An unknown message id is not an error: it has no events, and neither
     * does a message from another tenant. The latest event per recipient is
     * the state that recipient's copy is in.
     *
     * The gateway is asked for pages and they are joined here. Its stores
     * order a message's events differently, so they are sorted here by time,
     * keeping the gateway's order between two that share a timestamp. Each
     * event is returned once. It stops with an exception rather than return a
     * history cut short: at the first page token handed out twice, or after
     * MAX_EVENT_PAGES pages.
     *
     * Nothing is retried. Reading changes nothing, so any exception is safe to
     * repeat by calling again.
     *
     * @return list<DeliveryEvent>
     *
     * @throws InvalidMessageException no message id, or one that cannot be encoded as json
     * @throws AuthException           the key was missing, rejected, or lacks events:read
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete, the gateway would not stop
     *                                 paging, or it sent a timestamp that is not one
     */
    public function messageEvents(string $messageId): array
    {
        // The gateway reads an empty message id as no filter at all, and
        // answers with every event the tenant has.
        if ($messageId === '') {
            throw new InvalidMessageException('panmail: a message id is required');
        }
        $request = ['pageSize' => self::EVENT_PAGE_SIZE, 'messageId' => $messageId];

        $events = [];
        $seen = [];
        $followed = [];

        for ($page = 0; $page < self::MAX_EVENT_PAGES; $page++) {
            $body = self::encodeRequest($request, 'the message id');
            $decoded = $this->post(self::LIST_EVENTS_PROCEDURE, $body, $this->classify(...), 'a page of events');

            $listed = $decoded['events'] ?? [];
            foreach (is_array($listed) ? $listed : [] as $item) {
                if (!is_array($item)) {
                    continue;
                }
                $event = self::deliveryEvent($item);
                if (isset($seen[$event->id])) {
                    continue;
                }
                $seen[$event->id] = true;
                $events[] = $event;
            }

            $token = self::text($decoded['nextPageToken'] ?? '');
            if ($token === '') {
                // usort is stable, so two events in the same instant keep the
                // gateway's order. No time sorts first, as Go's zero time does.
                usort(
                    $events,
                    static fn (DeliveryEvent $a, DeliveryEvent $b): int => $a->timestamp <=> $b->timestamp
                );

                return $events;
            }
            if (isset($followed[$token])) {
                throw self::repeatedToken($token);
            }
            $followed[$token] = true;
            $request['pageToken'] = $token;
        }

        throw new TransportException(
            'panmail: the gateway was still paging after ' . self::MAX_EVENT_PAGES . ' pages of '
            . self::EVENT_PAGE_SIZE . ' events for one message'
        );
    }

    /**
     * What the mail provider answered about the copy of a message that one
     * event is about, given that event's id from messageEvents(): at most one
     * answer of each kind, the newest. Every event of the same message and
     * recipient has the same answers, so one call per recipient is enough.
     *
     * It is empty when the gateway has none: the message has not been tried
     * yet, its event is too old, or the gateway predates provider responses.
     * WhatsApp, Telegram and push sends carry theirs on each delivery instead.
     *
     * The key needs the events:read scope. Nothing is retried; reading changes
     * nothing.
     *
     * @return list<ProviderResponse>
     *
     * @throws InvalidMessageException no event id
     * @throws AuthException           the key was missing, rejected, or lacks events:read
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete
     */
    public function eventResponses(string $eventId): array
    {
        if ($eventId === '') {
            throw new InvalidMessageException('panmail: an event id is required');
        }
        // The gateway's answer carries the whole email, attachments and all,
        // unless told to leave it out.
        $body = self::encodeRequest(['id' => $eventId, 'omitMessage' => true], 'the event id');
        $decoded = $this->post(self::GET_EVENT_PROCEDURE, $body, $this->classify(...), 'an event');

        return self::providerResponses($decoded['responses'] ?? []);
    }

    /** @return list<ProviderResponse> */
    private static function providerResponses(mixed $listed): array
    {
        $out = [];
        foreach (is_array($listed) ? $listed : [] as $r) {
            if (!is_array($r)) {
                continue;
            }
            $kind = self::text($r['kind'] ?? '');
            $out[] = new ProviderResponse(
                kind: $kind === '' ? ProviderResponseKind::UNSPECIFIED : $kind,
                source: self::text($r['source'] ?? ''),
                via: self::text($r['via'] ?? ''),
                httpStatus: (int) self::text($r['httpStatus'] ?? 0),
                body: self::text($r['body'] ?? ''),
                at: self::timestamp($r['at'] ?? null),
            );
        }

        return $out;
    }

    /**
     * Whether $address is on the tenant's suppression list, the list that
     * turns a send to it into a SuppressedRecipientException.
     *
     * The gateway compares addresses as mailboxes, not strings: "Alice
     * <Alice@Example.COM>" and "alice@example.com" are the same entry.
     *
     * The key needs the suppressions:read scope, which no key has by default.
     * Nothing is retried, and checking changes nothing, so any exception is
     * safe to repeat.
     *
     * @throws InvalidMessageException no address, or one that cannot be encoded as json
     * @throws AuthException           the key was missing, rejected, or lacks suppressions:read
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete
     */
    public function checkSuppression(string $address): SuppressionCheck
    {
        $decoded = $this->post(
            self::CHECK_SUPPRESSION_PROCEDURE,
            self::suppressionBody($address),
            $this->classify(...),
            'a suppression check'
        );

        // protobuf JSON leaves false and "" out, so an address not on the
        // list is an empty object.
        return new SuppressionCheck(
            suppressed: ($decoded['isSuppressed'] ?? false) === true,
            reason: self::text($decoded['reason'] ?? ''),
        );
    }

    /**
     * Takes $address off the tenant's suppression list, so that sends to it
     * are accepted again.
     *
     * Removing an address that is not on the list succeeds, so a removal is
     * safe to repeat; that is also why nothing is retried here.
     *
     * The address was usually put there for a reason: a hard bounce or a
     * complaint. Mailing it again without that reason having gone away is how
     * a sending reputation is spent. Check the reason first.
     *
     * The key needs the suppressions:write scope, which no key has by default
     * and which also lets the key add and import suppressions.
     *
     * @throws InvalidMessageException no address, or one that cannot be encoded as json
     * @throws AuthException           the key was missing, rejected, or lacks suppressions:write
     * @throws ApiException            any other refusal
     * @throws TransportException      the request did not complete
     */
    public function removeSuppression(string $address): void
    {
        $this->post(
            self::REMOVE_SUPPRESSION_PROCEDURE,
            self::suppressionBody($address),
            $this->classify(...),
            'a removal result'
        );
    }

    /**
     * Asks the gateway whether it can serve requests right now. Returning
     * without throwing means it said it can.
     *
     * It calls the gateway's /readyz endpoint, the one a load balancer uses,
     * which checks the gateway's own dependencies — its database — rather than
     * just whether the process is up. A NotReadyException is the gateway
     * saying no and naming why. Any other exception means the question did not
     * get the gateway's answer: treat it as not ready too, but it is the path
     * to the gateway, not the gateway, that is worth looking at.
     *
     * It sends no API key. The endpoint is unauthenticated, because a load
     * balancer has to reach it, and a tenant's sending credential has no
     * business on a request that does nothing with it. The headers option is
     * sent, since a proxy that demands a header for a send demands it here too.
     *
     * The request is a POST with an empty body. The gateway answers readiness
     * on any method, and Transport has only ever sent POST, so both clients
     * send the same request rather than this one breaking every custom
     * transport to send a GET.
     *
     * The gateway caches its answer for a second, so calling this in a loop
     * does not reach the database any faster than that. Nothing is retried,
     * and the timeout option bounds it as it bounds a send.
     *
     * @throws NotReadyException  the gateway said it cannot serve, and why
     * @throws ApiException       any other answer that was not a 200
     * @throws TransportException the request did not complete, or a 200 carried no readiness answer
     */
    public function ready(): void
    {
        $response = $this->transport->send($this->baseUrl . self::READY_PATH, $this->extraHeaders, '', $this->timeout);

        $body = $response->body;
        $state = '';
        /** @var list<string> $failed */
        $failed = [];
        if (strlen($body) <= self::MAX_READY_BYTES) {
            // Only these two fields: the answer carries nothing else a caller
            // needs, and reading nothing else means nothing else can be
            // handed back.
            $decoded = json_decode($body, true);
            if (is_array($decoded)) {
                $state = self::text($decoded['status'] ?? '');
                $names = $decoded['failed'] ?? [];
                foreach (is_array($names) ? $names : [] as $name) {
                    $failed[] = self::text($name);
                }
            }
        }

        if ($response->status === 200 && $state === 'ready') {
            return;
        }
        if ($response->status === 200) {
            // A 200 alone is not "ready". A gateway older than /readyz, or a
            // proxy routing every unknown path to a web app, answers it with a
            // page — and calling that ready is the one wrong answer this
            // method must not give.
            throw new TransportException(
                'panmail: ' . self::READY_PATH . ' answered 200 without a readiness answer; '
                . 'the gateway may be too old to have one, or something in front of it served the path'
            );
        }
        if ($response->status === 503 && $state !== '') {
            // Quoted because the gateway wrote them and a log will read them.
            $message = 'panmail: the gateway is not ready: ' . self::quote($state);
            if ($failed !== []) {
                $message .= ', failing ' . implode(', ', array_map(self::quote(...), $failed));
            }

            throw new NotReadyException($message, $state, $failed, $response->status);
        }

        // Not classified: /readyz is not a Connect procedure, so a status
        // means only itself here. A 401 or 403 is something in front of the
        // gateway, and calling it a key the gateway refused would be wrong,
        // since no key was sent. The code is whatever the body carried, as the
        // Go client keeps it, and no more.
        [, $message] = self::refusalOf($response);
        $decoded = json_decode($body, true);
        $code = is_array($decoded) ? self::text($decoded['code'] ?? '') : '';

        throw new ApiException("panmail: $code: $message", $code, $response->status);
    }

    /** A string the gateway wrote, quoted and escaped for a log line, as Go's %q would. */
    private static function quote(string $text): string
    {
        return '"' . addcslashes($text, "\0..\37\"\\\177") . '"';
    }

    /**
     * The gateway answers a check of no address with "not suppressed", which
     * is true and useless, and refuses a removal of one. Neither is worth a
     * round trip.
     */
    private static function suppressionBody(string $address): string
    {
        if ($address === '') {
            throw new InvalidMessageException('panmail: an email address is required');
        }

        return self::encodeRequest(['email' => $address], 'the address');
    }

    /**
     * The part of a listed event a sender needs; see DeliveryEvent.
     *
     * @param array<mixed> $item
     */
    private static function deliveryEvent(array $item): DeliveryEvent
    {
        // protobuf JSON leaves a zero value out, so no type is UNSPECIFIED; a
        // value the enum has no name for is a bare number, kept as its
        // decimal spelling.
        $type = self::text($item['type'] ?? '');

        return new DeliveryEvent(
            id: self::text($item['id'] ?? ''),
            messageId: self::text($item['messageId'] ?? ''),
            type: $type === '' ? Status::UNSPECIFIED : $type,
            recipient: self::text($item['recipient'] ?? ''),
            timestamp: self::timestamp($item['timestamp'] ?? null),
            providerId: self::text($item['providerId'] ?? ''),
            reason: self::text($item['errorMessage'] ?? ''),
        );
    }

    /** A protobuf JSON Timestamp; see Rfc3339. */
    private static function timestamp(mixed $value): ?\DateTimeImmutable
    {
        if ($value === null) {
            return null;
        }
        $text = self::text($value);
        $parsed = Rfc3339::parse($text);
        if ($parsed === null) {
            throw new TransportException("panmail: the gateway sent a timestamp that is not one: \"$text\"");
        }

        return $parsed;
    }

    /**
     * @param array<string, mixed> $request
     */
    private static function encodeRequest(array $request, string $what): string
    {
        try {
            return json_encode($request, JSON_THROW_ON_ERROR | JSON_UNESCAPED_SLASHES);
        } catch (JsonException $e) {
            // Invalid UTF-8. Left alone this escapes as a bare JsonException,
            // which no catch written from a @throws list would stop.
            throw new InvalidMessageException(
                "panmail: $what could not be encoded as json: " . $e->getMessage(),
                0,
                $e
            );
        }
    }

    private static function repeatedToken(string $token): TransportException
    {
        // Escaped because the gateway wrote it and a log will read it: a
        // newline in a token would otherwise start a line of its own.
        $quoted = addcslashes($token, "\0..\37\"\\\177");

        return new TransportException(
            "panmail: the gateway handed out page token \"$quoted\" a second time; "
            . 'refusing to read the same pages again'
        );
    }

    /**
     * One round trip to a procedure, returning the decoded body of a 200.
     *
     * @param callable(Response): ApiException $classify what this procedure's refusals mean
     * @param string                           $expected what the body should have been, for the
     *                                                   error when it is json but not an object
     *
     * @return array<mixed>
     */
    private function post(string $procedure, string $body, callable $classify, string $expected): array
    {
        try {
            return $this->exchange($procedure, $body, $classify, $expected);
        } catch (UnknownOutcome $unknown) {
            // Only a keyed send repeats an unknown outcome; anything else
            // reports it as what it is.
            throw $unknown->error;
        }
    }

    /**
     * post(), with an unknown outcome marked as one for send() to decide on.
     *
     * @param callable(Response): ApiException $classify
     *
     * @return array<mixed>
     *
     * @throws UnknownOutcome the request did not complete, or the gateway answered "aborted"
     */
    private function exchange(string $procedure, string $body, callable $classify, string $expected): array
    {
        try {
            $response = $this->transport->send($this->baseUrl . $procedure, $this->headers, $body, $this->timeout);
        } catch (TransportException $e) {
            // The request did not complete, so whether the gateway acted on it
            // is unknown. Marked rather than thrown as it is so send() can tell
            // it from the TransportExceptions this method throws itself, about
            // an answer that did arrive.
            throw new UnknownOutcome($e);
        }

        if ($response->status !== 200) {
            $refusal = $classify($response);
            // The gateway's answer to a keyed send racing another with the
            // same key, whose result it could not read yet. Asking again finds
            // the first message — for a keyed send; see send().
            if ($refusal->connectCode === 'aborted') {
                throw new UnknownOutcome($refusal);
            }
            throw $refusal;
        }

        try {
            /** @var mixed $decoded */
            $decoded = json_decode($response->body, true, 512, JSON_THROW_ON_ERROR);
        } catch (JsonException $e) {
            throw new TransportException(
                "panmail: the gateway's response was not json: " . trim($response->body),
                0,
                $e
            );
        }
        if (!is_array($decoded)) {
            throw new TransportException(
                "panmail: the gateway's response was not $expected: " . trim($response->body)
            );
        }

        return $decoded;
    }

    /**
     * The part of a listed provider a sender needs. The gateway also sends its
     * configuration, timestamps, send ceilings and tenant id; none of that is
     * read, so none of it is kept.
     *
     * @param array<mixed> $item
     */
    private static function provider(array $item): Provider
    {
        $senders = [];
        $allowed = $item['allowedSenders'] ?? [];
        foreach (is_array($allowed) ? $allowed : [] as $sender) {
            $senders[] = self::text($sender);
        }

        // protobuf JSON leaves a zero value out, so no type is UNSPECIFIED. A
        // value the enum has no name for arrives as a bare number instead —
        // provider_type.proto reserves 2 to 5 because stored rows may still
        // carry them — and text() keeps it as its decimal spelling rather than
        // failing the list over one old row.
        $type = self::text($item['type'] ?? '');

        return new Provider(
            id: self::text($item['id'] ?? ''),
            name: self::text($item['name'] ?? ''),
            type: $type === '' ? ProviderType::UNSPECIFIED : $type,
            allowedSenders: $senders,
        );
    }

    /**
     * Casts what the gateway sent, without letting a structured value where a
     * scalar belongs raise a warning mid-cast.
     */
    private static function text(mixed $value): string
    {
        return is_scalar($value) ? (string) $value : '';
    }

    /**
     * Turns a refusal of a send into something a caller can act on.
     *
     * The gateway answers both of its capacity refusals with resource_exhausted,
     * deliberately: they are the same answer to the client — you are asking for
     * more than you may have. What separates them is Retry-After, which the rate
     * limiter sets and the backlog check does not, because only one of the two
     * has a delay worth quoting. That is the discrimination here, and it is why
     * removing Retry-After from the rate refusal would silently reclassify every
     * rate limit as a full queue.
     */
    private function classifySend(Response $response): ApiException
    {
        [$code, $message] = self::refusalOf($response);
        $status = $response->status;

        return match ($code) {
            'resource_exhausted' => $this->capacityRefusal($message, $code, $status, $response),
            // The gateway's answer to a suppressed recipient, and only to that
            // on the send path. Before it had a code for this, a suppressed
            // recipient arrived as "unknown" with a 500 and was
            // indistinguishable from the gateway having broken.
            'failed_precondition' => new SuppressedRecipientException(
                "panmail: a recipient is suppressed, so the whole message was refused: $message",
                $code,
                $status
            ),
            // A send's idempotency key reused for a different request, and
            // only that on the send path.
            'already_exists' => new IdempotencyKeyConflictException(
                "panmail: the idempotency key was already used for a different message: $message",
                $code,
                $status
            ),
            default => self::classifyCode($code, $message, $status),
        };
    }

    /**
     * The push send's own reading of a refusal. already_exists is a reused
     * key, as on the mail send, but failed_precondition is the gateway unable
     * to decrypt the provider's credentials — not a suppressed recipient — and
     * nothing on this path is rate limited, so neither is read into a class.
     */
    private function classifyPush(Response $response): ApiException
    {
        [$code, $message] = self::refusalOf($response);
        if ($code === 'already_exists') {
            return new IdempotencyKeyConflictException(
                "panmail: the idempotency key was already used for a different push: $message",
                $code,
                $response->status
            );
        }

        return self::classifyCode($code, $message, $response->status);
    }

    /**
     * The WhatsApp send's reading of a refusal: already_exists is a reused
     * key. Nothing on this procedure is a suppressed recipient, so a
     * failed_precondition is left an ApiException rather than read as one.
     */
    private function classifyWhatsApp(Response $response): ApiException
    {
        [$code, $message] = self::refusalOf($response);
        if ($code === 'already_exists') {
            return new IdempotencyKeyConflictException(
                "panmail: the idempotency key was already used for a different WhatsApp send: $message",
                $code,
                $response->status
            );
        }

        return self::classifyCode($code, $message, $response->status);
    }

    /**
     * The Telegram send's reading of a refusal: already_exists is a reused
     * key. Nothing on this procedure is a suppressed recipient, so a
     * failed_precondition is left an ApiException rather than read as one.
     */
    private function classifyTelegram(Response $response): ApiException
    {
        [$code, $message] = self::refusalOf($response);
        if ($code === 'already_exists') {
            return new IdempotencyKeyConflictException(
                "panmail: the idempotency key was already used for a different Telegram send: $message",
                $code,
                $response->status
            );
        }

        return self::classifyCode($code, $message, $response->status);
    }

    /**
     * Turns a refusal of any other call into something a caller can act on.
     */
    private function classify(Response $response): ApiException
    {
        [$code, $message] = self::refusalOf($response);

        return self::classifyCode($code, $message, $response->status);
    }

    /**
     * The part of classifySend() that holds for every call: a key the gateway
     * would not take. Everything else keeps its code as an ApiException. The
     * other refusals with classes of their own are answers to a send — a full
     * queue, a suppressed recipient — and would be lies read into the same code
     * from a listing.
     */
    private static function classifyCode(string $code, string $message, int $status): ApiException
    {
        return match ($code) {
            'unauthenticated', 'permission_denied' => new AuthException(
                "panmail: the api key was not accepted: $message",
                $code,
                $status
            ),
            default => new ApiException("panmail: $code: $message", $code, $status),
        };
    }

    /**
     * The Connect code and message a refusal carries.
     *
     * @return array{string, string}
     */
    private static function refusalOf(Response $response): array
    {
        $payload = $response->body;
        $status = $response->status;
        $code = '';
        $message = '';

        $decoded = json_decode($payload, true);
        if (is_array($decoded)) {
            // Through self::text for the same reason the send result is: a
            // structured value where a scalar belongs raises "Array to string
            // conversion" mid-cast and leaves the caller holding the word
            // "Array" instead of a reason.
            $code = self::text($decoded['code'] ?? '');
            $message = self::text($decoded['message'] ?? '');
        }
        if ($message === '') {
            $message = trim($payload);
        }
        // A proxy's error page can be a megabyte. The status and code say what
        // happened; the message is for a log line, and should fit in one.
        if (strlen($message) > self::MAX_ERROR_MESSAGE_BYTES) {
            // Without mbstring, which is not a requirement: drop the last
            // multibyte sequence so the cut never leaves half a character.
            $cut = substr($message, 0, self::MAX_ERROR_MESSAGE_BYTES);
            $message = (string) preg_replace('/[\xC0-\xFF][\x80-\xBF]*$/', '', $cut) . '…';
        }

        // Fall back to the HTTP status when the body carried no code, which is
        // what a proxy returning its own error page looks like. Deliberately no
        // entry for 400: the gateway sends both failed_precondition and
        // invalid_argument as 400, so a status with no code cannot tell them
        // apart and guessing would misclassify one of them.
        if ($code === '') {
            $code = match ($status) {
                429 => 'resource_exhausted',
                401 => 'unauthenticated',
                403 => 'permission_denied',
                default => '',
            };
        }

        return [$code, $message];
    }

    private function capacityRefusal(
        string $message,
        string $code,
        int $status,
        Response $response,
    ): ApiException {
        $raw = $response->header('Retry-After');
        if ($raw === null) {
            return new BacklogFullException(
                "panmail: the tenant's queue is too deep to accept more: $message",
                $code,
                $status
            );
        }

        // A header this client cannot read is not a reason to call the refusal
        // something else: it is still a rate limit, just one with no usable
        // delay attached.
        $seconds = ctype_digit(trim($raw)) ? (int) trim($raw) : 0;

        return new RateLimitedException(
            "panmail: send rate exceeded, retry after {$seconds}s: $message",
            $seconds,
            $code,
            $status
        );
    }

    /**
     * Refuses a header that would not survive being written to the wire as
     * written.
     *
     * CurlTransport builds a header line by joining the name and value with a
     * colon, so a carriage return or newline in either ends the line early and
     * everything after it becomes a header of its own. A tracing header built
     * out of something a user supplied is exactly where that turns into a
     * request the caller did not write.
     *
     * @param array<string, string> $headers
     */
    private static function validateHeaders(array $headers): void
    {
        foreach ($headers as $name => $value) {
            $name = (string) $name;
            if ($name === '' || preg_match('/^[!#$%&\'*+.^_`|~0-9A-Za-z-]+$/', $name) !== 1) {
                throw new InvalidMessageException(
                    "panmail: \"$name\" is not a header name"
                );
            }
            // Tab is allowed; nothing else below space is, and CR and LF are
            // the two that end the line.
            if (preg_match('/[\x00-\x08\x0a-\x1f\x7f]/', $value) === 1) {
                throw new InvalidMessageException(
                    "panmail: the value of header \"$name\" contains a control character; "
                    . 'a carriage return or newline there would add a header of its own'
                );
            }
        }
    }

    /**
     * Is this host this machine — the one place plaintext http carries the api
     * key no further than the process next to it?
     */
    private static function isLoopback(string $host): bool
    {
        // parse_url keeps the brackets on an IPv6 literal.
        $host = strtolower(trim($host, '[]'));

        if ($host === 'localhost' || $host === '::1') {
            return true;
        }

        // The whole of 127.0.0.0/8, not just 127.0.0.1.
        return filter_var($host, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) !== false
            && str_starts_with($host, '127.');
    }

    private function validateBaseUrl(string $baseUrl): void
    {
        if ($baseUrl === '') {
            throw new InvalidMessageException('panmail: a base url is required');
        }

        $parsed = parse_url($baseUrl);
        if ($parsed === false) {
            throw new InvalidMessageException("panmail: base url is not a url: $baseUrl");
        }
        // A missing scheme is the usual mistake — "mail.example.com" parses
        // happily as a path, and the failure it causes surfaces much later as
        // an unreadable transport error.
        $scheme = $parsed['scheme'] ?? '';
        if ($scheme !== 'http' && $scheme !== 'https') {
            throw new InvalidMessageException(
                "panmail: base url needs an http or https scheme, got \"$baseUrl\""
            );
        }
        if (($parsed['host'] ?? '') === '') {
            throw new InvalidMessageException("panmail: base url has no host: \"$baseUrl\"");
        }
        // The api key is a tenant-wide sending credential and http puts it on
        // the wire in the clear. Loopback is exempt because a gateway on
        // localhost is how the thing is developed against, and there is no
        // network to listen on.
        if ($scheme === 'http' && !self::isLoopback((string) $parsed['host'])) {
            throw new InvalidMessageException(
                "panmail: base url \"$baseUrl\" uses http, which would send the api key in "
                . 'cleartext; use https, or http only against a loopback host'
            );
        }
        // Userinfo is deprecated in RFC 3986 for the reason it matters here:
        // the url travels into every error this client reports, and an error
        // is a thing that gets logged. The api key is the credential; if
        // something in front of the gateway wants basic auth too, the headers
        // option is where it goes.
        if (isset($parsed['user']) || isset($parsed['pass'])) {
            throw new InvalidMessageException(
                'panmail: base url must not carry credentials; the api key authenticates '
                . 'the send, and a password in the url ends up in logs'
            );
        }
    }
}
