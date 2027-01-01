# Changelog

All notable changes to this project are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Both language packages take their version from the tag, so they are always released together.

## [Unreleased]

### Added

- **What the provider answered** — each delivery that `WhatsAppMessage`,
  `TelegramMessage` and `PushMessage` read back now has `Responses`
  (`$delivery->responses` in PHP): the provider's own JSON for the send and,
  for WhatsApp, for the delivery result, with who answered, the HTTP status and
  the time. A bulk WhatsApp send has its own on the message. For email, the new
  `Client.EventResponses` / `$client->eventResponses()` takes an event's id
  from `MessageEvents` and returns the same (`events:read`). Tokens and secrets
  are already hidden by the gateway. It is for showing and logging: the shape
  is the provider's and can change. It needs a gateway with provider responses;
  an older one gives an empty list.

- **Rust client** — a third client, in `rust/` (crate `panmail`), on the
  kinetio runtime through kinetio-http's HTTP/1.1 client connection: no Tokio.
  `Client::send`, `list_providers`, `check_suppression`, `remove_suppression`
  and `ready`, with the same rules as Go (typed refusals, rate limits waited
  out only when asked, unknown outcomes repeated only with a key and when
  asked, redirects refused, https required off loopback, 1 MiB bound), and
  `WebhookVerifier` for receiving. A warm send allocates nothing, and
  verifying a webhook allocates nothing; `rust/tests/alloc.rs` counts. JSON,
  base64, SHA-256 and HMAC are written in the crate, which has no dependency
  of its own beyond kinetio-http, and none at all without its default
  `client` feature. It speaks the same wire contract, so it works against
  panmail v2 and v3 alike. Events, push, WhatsApp, Telegram and typed webhook
  payloads are not in it yet.

- **`InvalidMessageError` (Go)** — a send this client refuses before sending
  it (`Send`, `SendPush`, `ValidatePush`, `SendTelegram`, `SendWhatsApp`,
  `ReplyWhatsApp`: a missing, out-of-range or contradictory field, or a send
  that cannot be encoded) is now an `*InvalidMessageError`, the counterpart of
  PHP's `InvalidMessageException`. It used to be a bare error, which a caller
  could not tell from a send whose outcome is unknown, so one guarding against
  duplicates had to keep its guard on a message that never left. The text is
  unchanged, and `errors.Is` still finds the sentinels underneath, such as
  `ErrNoTelegramIdempotencyKey`.

- **Telegram** — `Client.SendTelegram`, `Client.TelegramMessage` and
  `Client.UploadTelegramMedia` in Go, `$client->sendTelegram()`,
  `$client->telegramMessage()` and `$client->uploadTelegramMedia()` in PHP,
  sending text or a file (photo, document, video, audio, voice, animation),
  with formatting and inline buttons, through one of a gateway's Telegram bots
  to one chat or many, and reading a send back. Every send needs an
  idempotency key; a reused one is `IdempotencyKeyConflictError` /
  `IdempotencyKeyConflictException`, and with transport retries on, a send
  whose outcome is unknown is asked again. An upload is never retried.
  `TelegramOutcome` and `TelegramFailure` hold the gateway's enum names,
  checked against new fixtures. The four Telegram webhook events are new
  trigger constants, and `ParseWebhook` / `Webhook::parse` decode them into
  `TelegramEvent`, `TelegramInbound` (a message, an edit or a button press)
  and `TelegramChatStatus`; `PROVIDER_*` now covers Telegram bots too.
  `telegram.proto` joins the synced protos. It needs a gateway with the
  Telegram service.

- **WhatsApp history, search, uploads and the 24-hour window** —
  `Client.WhatsAppHistory` / `$client->whatsAppHistory()` reads everything said
  to and by one number (template sends with their status and failure reason,
  the customer's messages, replies), with each conversation's `WindowOpen` and
  `WindowClosesAt`. `Client.SearchWhatsApp` /
  `$client->searchWhatsAppMessages()` finds chat messages by their words or a
  customer's name or number (both `whatsapp:read`).
  `Client.UploadWhatsAppMedia` / `$client->uploadWhatsAppMedia()` puts a file
  on Qontak's storage and returns its URL (`whatsapp:send`). A reply after the
  24-hour window is now `ErrWhatsAppWindowClosed` (Go, `errors.Is`; the
  `*APIError` is still underneath) or `WhatsAppWindowClosedException` (PHP,
  an `ApiException`). Needs a gateway with the WhatsApp history change.

- **Checking a push, answering a customer, finding a template** —
  `Client.ValidatePush` / `$client->validatePush()` asks FCM to check a push
  without delivering it and returns each target's outcome (`push:send`).
  `Client.ReplyWhatsApp` / `$client->replyWhatsApp()` sends a free text or
  media message into a conversation inside WhatsApp's 24-hour window, through
  the provider the conversation came in on, and returns it as a
  `WhatsAppChatMessage` with its `WhatsAppDirection`; it is never retried
  (`whatsapp:send`). `Client.WhatsAppTemplates` /
  `$client->whatsAppTemplates()` lists a provider's synced templates as
  `WhatsAppTemplate` (`whatsapp:read`). All three need a gateway with the
  WhatsApp providers change (Qontak, Meta's Cloud API or Twilio).

- **WhatsApp** — `Client.SendWhatsApp` and `Client.WhatsAppMessage` in Go,
  `$client->sendWhatsApp()` and `$client->whatsAppMessage()` in PHP, sending an
  approved template through a gateway's WhatsApp provider (Qontak, Meta's Cloud API or
  Twilio) to one number or many (`DIRECT`, or `BULK` as one Qontak broadcast
  for Qontak providers, which may be scheduled)
  and reading a send back. Every send needs an idempotency key; a reused one is
  `IdempotencyKeyConflictError` / `IdempotencyKeyConflictException`, and with
  transport retries on, a send whose outcome is unknown is asked again.
  `WhatsAppMode`, `WhatsAppOutcome` and `WhatsAppStatus` hold the gateway's
  enum names, the last two checked against new fixtures. The five WhatsApp
  webhook events are new trigger constants, and `ParseWebhook` /
  `Webhook::parse` decode them into `WhatsAppEvent`, `WhatsAppInbound` (a
  customer's message, with the end of its reply window) and
  `WhatsAppTemplateStatus`; `PROVIDER_*` now covers WhatsApp providers too. It
  needs a gateway with the WhatsApp service.

- **Push notifications** — `Client.SendPush` and `Client.PushMessage` in Go,
  `$client->sendPush()` and `$client->pushMessage()` in PHP, sending through a
  gateway's Firebase Cloud Messaging provider and reading a push back. Every
  push needs an idempotency key; a reused one is
  `IdempotencyKeyConflictError` / `IdempotencyKeyConflictException`, and with
  transport retries on, a push whose outcome is unknown is asked again.
  `PushOutcome` and `PushPlatform` hold the gateway's enum names, checked
  against new fixtures. The seven push webhook events are new trigger
  constants, and `ParseWebhook` / `Webhook::parse` decode them into `PushEvent`
  (the full device token included, on `PUSH_TOKEN_INVALID`) and
  `PushProviderHealth`. It needs a gateway with the push service.

- **Reusable webhook verifier** — `NewWebhookVerifier(secret, opts...)`
  returns a `WebhookVerifier` whose `Verify` and `Parse` run the same checks
  as `VerifyWebhook` and `ParseWebhook` but keep the keyed HMAC between
  calls: 3 allocations per verification instead of 16, and safe for
  concurrent use. `VerifyWebhook` itself went from 16 to 13. Both are held
  to those counts by a test.

- **Readiness** — `Client.Ready` in Go and `$client->ready()` in PHP ask the
  gateway's `/readyz` whether it can serve right now, database included.
  `NotReadyError` / `NotReadyException` is the gateway saying no, with the
  dependencies that failed in `Failed` / `$failed`, or that it is shutting
  down. No API key is sent. A 200 counts only when its body says `ready`.
  It needs a gateway that serves `/readyz`.

- **Allowed senders on listed providers** — `Provider.AllowedSenders` in Go and
  `$provider->allowedSenders` in PHP: the From addresses a provider will send
  as, each an exact address or a whole domain written `*@domain`. It is the
  gateway's `allowed_senders` field, which replaced `allowed_domains` in
  gsoultan/panmail. It needs a gateway that has the field: an older one sends
  only `allowedDomains`, which the clients no longer read.

- **Replies, read receipts, Sent copies and inline images** — on `Message`,
  `ReplyTo`, `InReplyTo`, `References`, `ReadReceiptTo` and `SaveSentCopy` in
  Go, and the `replyTo`, `inReplyTo`, `references`, `readReceiptTo` and
  `saveSentCopy` arguments in PHP; on `Attachment`, `ContentID` / `contentId`.
  They are the `reply_to`, `in_reply_to`, `references`,
  `disposition_notification_to` and `save_sent_copy` fields of
  `SendEmailRequest` and `Attachment.content_id`, which the gateway added in
  gsoultan/panmail#74 and #75. Message-IDs and content ids are checked against
  the gateway's rules before a send. A gateway that predates them ignores the
  fields.

### Changed

- `proto/` is re-synced with the gateway and carries the new fields.
  `event_service.proto` now has the gateway's `StreamDashboard` stream, and
  its `PerformanceSample` reports `push_per_second` beside the email rate, so
  the dashboard can show every channel. Neither SDK calls the stream; it is
  there for anyone generating their own client.

### Removed

- **`Provider.AllowedDomains` (Go) and `$provider->allowedDomains` (PHP).**
  Read `AllowedSenders` / `allowedSenders`; a domain that was `example.com`
  there is `*@example.com` now. This is a breaking change to `Provider`.

## [0.1.0] — 2026-10-10

The first stable release. Beyond sending and listing providers, the clients now
read a message's delivery events, check and lift suppressions, and parse
verified webhooks into typed events. With an idempotency key, a send whose
outcome is unknown can finally be retried safely; it needs gateway v2.0.0.
Responses are bounded, so a proxy's endless error page can no longer hold a
call open.

### Added

- **Idempotency keys** — `Message.IdempotencyKey` in Go, the `idempotencyKey`
  argument of `Message` in PHP, sent as the `idempotencyKey` field of
  `SendEmailRequest`. The gateway remembers a key for 24 hours with the message
  it accepted and answers a repeat with that message instead of queueing
  another. A key is checked against the gateway's rule — at most 255 printable
  ASCII characters — before it is sent, and travels only in the body, never as
  the `Idempotency-Key` header.

  The same key with a different message is refused with the new
  `IdempotencyKeyConflictError` / `IdempotencyKeyConflictException`
  (`already_exists` on a send; a plain `APIError` / `ApiException` anywhere
  else).

  `WithTransportRetries(n)` / `transportRetries` repeats a **keyed** send whose
  outcome is unknown — a request that did not complete, or the gateway's
  `aborted` for a concurrent send with the same key — up to `n` times, waiting
  0.1 s doubling to 2 s. Off by default. A send without a key is still never
  repeated after an unknown outcome. Use it only against a gateway that
  supports keys: one that predates them ignores the field, and retrying there
  sends duplicates.

  The gateway added the field in gsoultan/panmail#72, and `proto/` now carries
  it.

- **A message's delivery events** — `Client.MessageEvents` in Go and
  `Client::messageEvents` in PHP, over the gateway's
  `EventService.ListEvents` filtered by message id. The key needs
  `events:read`, which no key has by default.

  One call returns the message's whole history, every recipient, oldest
  first, each event once; the gateway's two stores order it differently. An
  empty message id is refused before it is sent, because the gateway reads it
  as no filter and would answer with every event in the tenant. Pages of 100;
  a repeated page token or more than 50 pages is an error rather than a
  history cut short.

  A `DeliveryEvent` carries its id, message id, type, recipient, time,
  provider id and reason. The subject, provider name, tenant and the
  provider's free-form metadata are not decoded.

  `event_service.proto` joins the verbatim copies in `proto/` and the drift
  check.

- **Suppressions** — `CheckSuppression` / `checkSuppression` reports whether an
  address is on the tenant's suppression list and why, for a key with
  `suppressions:read`; `RemoveSuppression` / `removeSuppression` lifts it, for
  a key with `suppressions:write`. Neither scope is granted by default. The
  gateway compares mailboxes rather than strings. An empty address is refused
  before it is sent; nothing is retried, and a removal of an address not on
  the list succeeds, so it is safe to repeat. `suppression_service.proto` and
  `suppression.proto` join `proto/` and the drift check.

- **Typed webhook payloads** — `ParseWebhook` in Go and `Webhook::parse` in
  PHP verify a delivery exactly as before, then decode its data by event into
  `MailEvent` (sent, delivered, opened, clicked, bounced, rejected),
  `MailHeld`, `MailHoldOutcome` (released, quarantine-rejected, expired) or
  `InboundMail`. The shapes are the gateway's Go struct tags, since it
  marshals webhooks with `encoding/json`: snake_case, a delivery event's type
  as an `EmailEventType` number — turned back into its `Status` name — and an
  inbound timestamp as `{seconds, nanos}`. Both suites parse the same gateway
  bytes from the new `testdata/webhook-payloads.json`, and
  `testdata/event-types.json` gains the enum's numbers.

  An event the client has no type for is returned verified with no payload,
  not refused, so a newer gateway's deliveries are not bounced into retries. A
  known event whose data is the wrong shape is refused rather than half
  decoded.

### Fixed

- **The webhook payload was documented wrong.** `docs/WIRE.md` showed `data`
  as `{"messageId", "reason"}`; it is the gateway's delivery event in
  snake_case, with the event type as a number. It now documents every payload.
- **Go: a refusal no longer waits for the rest of a long body.** After reading
  the first MiB of a response, the client drained everything that followed
  before returning, so a proxy's endless error page or a decompression bomb
  held `Send` until the HTTP client's own timeout (forever with a client that
  has none). It now discards at most 64 KiB and closes the connection.
- **PHP: a refusal behind a long proxy page is still a refusal.** A 429 whose
  body ran past 1 MiB was reported as a `TransportException`, which reads as an
  unknown outcome, so `rateLimitRetries` never applied. It is now classified
  from its status and headers, as the Go client already did.
- **Both: refusal messages are cut to 4 KiB.** An `APIError` / `ApiException`
  used to carry up to a megabyte of a proxy's HTML.

### Changed

- **PHP: one cURL handle per transport.** It is reset between requests rather
  than recreated, so consecutive sends and listing pages reuse the connection
  instead of paying a TCP and TLS handshake each.

## [0.1.0-rc.3] — 2026-09-28

The first call in these clients that is not a send. Listing the tenant's
providers means the ids a send takes no longer have to be copied off the Email
Providers page — for a key that also holds `providers:read`, which no key gets
by default.

Refusals are now read by the call that got them. Nothing changes for a send,
and a listing can no longer be told it hit a full queue.

### Added

- **Listing providers** — `Client.ListProviders` in Go and
  `Client::listProviders` in PHP, over the gateway's existing
  `EmailProviderService.ListEmailProviders`. It returns the ids a send takes,
  so an application no longer has to copy them off the Email Providers page.

  The key needs `providers:read`, which no key has by default; a sending key is
  refused with an `AuthError` / `AuthException` naming the scope.

  One call returns the whole list. The clients follow the gateway's pages, 50 at
  a time, and return each provider once — the gateway pages by offset, so one
  created mid-read arrives twice. They stop with an error at 200 pages, or at
  the first page token handed out twice, rather than return a list cut short
  that looks complete.

  A provider carries its id, name, type and allowed From domains, and nothing
  else. The gateway also returns each provider's configuration with its
  credentials cleared; none of it is needed to send, and not decoding it leaves
  a lapse in that clearing nowhere here to land.

  The type filter is checked against the answer. The gateway's Connect codec
  discards an enum name it does not know, so a misspelt type comes back as every
  provider; checked, it comes back as none.

  `ProviderType`'s constants are held to `testdata/provider-types.json`,
  generated from `provider_type.proto` like the other two fixtures. The
  generator now matches digits, without which it would have skipped
  `PROVIDER_TYPE_POP3` in silence.

- The three protos behind that call join the verbatim copies in `proto/` and the
  weekly drift check.

### Changed

- **A refusal is read by what it means on the call that got it.**
  `failed_precondition` is a suppressed recipient on a send and a plain
  `APIError` / `ApiException` anywhere else, and the same holds for the two
  capacity refusals. Nothing changes for a send.
- Go: a successful response over the 1 MiB bound is reported as that, as PHP
  already did, rather than as JSON that would not parse. A refusal over the
  bound is still classified by its status.
- PHP: `CurlTransport` reports that "the request did not complete" rather than
  "the send", because a listing goes through it too.
- Go: an `APIError` with no message says the gateway refused "the request", not
  "the send".

## [0.1.0-rc.2] — 2026-09-26

The first release in Go and PHP alone. The Node package is gone — see Removed —
and with it the only publishing step that ever needed a credential, so a tag is
now the whole release.

Re-checked against the gateway, which had moved. Three things this SDK asserted
turned out to be wrong rather than merely out of date, and all three were
assumptions about panmail that only broke when somebody opened it.

### Fixed

- **The SDKs promised delivery that a send does not promise.** Every client said
  a successful send means the gateway "will deliver" the message, and that a nil
  error / resolved promise means it "accepted responsibility for delivering" it.

  The gateway now lets a filter rule quarantine a message for review, and it
  answers a held message with the same `messageId` and the same
  `EMAIL_EVENT_TYPE_PENDING` as an accepted one —
  `send_email_usecase.go:409` and `:421` return byte-identical responses.
  Nothing in the response distinguishes them. So a successful send means the
  gateway took responsibility for *deciding* what happens next, which is either
  delivering the message or putting it in front of a person; and a caller who
  needs the difference has to subscribe to `MAIL_HELD` and `MAIL_EXPIRED`.

  Corrected in both clients, `docs/WIRE.md` and the README.

- **The webhook event vocabulary was documented wrong.** `docs/WIRE.md`, the
  README and every client's comments said the `X-Panmail-Event` header carries a
  dotted name like `mail.bounced`. It does not. The gateway dispatches with
  `event.String()` on a `WebhookTriggerEvent`, so what arrives is
  `WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED`, verbatim.

  The dotted names were fixtures in the gateway's own `delivery_test.go`, passed
  as arbitrary strings to a `string` parameter, and they were mistaken for the
  contract. A handler written from those docs compiles, runs, and never fires —
  the worst way to be wrong, because nothing reports it.

- **A comment in `ci.yml` claimed more protection than existed.** It said proto
  drift "is caught by the contract test in the panmail repo, which runs this SDK
  against the real middleware". The test was real, but behind a
  `//go:build sdkcontract` tag needing a `go.work` — it ran when somebody ran
  it.

  Since resolved on the gateway's side: its #17, on 2026-09-04, dropped the tag
  and took the published SDK as an ordinary test dependency, so it runs in every
  CI pass there. Two caveats remain and the comment now carries them — it guards
  the *published* SDK rather than `main`, and it is Go only, so PHP builds the
  same wire body with nothing comparing it to anything.

### Added

- **A typed refusal for a suppressed recipient** — `*SuppressedRecipientError`
  in Go and `SuppressedRecipientException` in PHP — classified from the
  gateway's new `failed_precondition`.

  A suppressed address refuses the **whole** message, not just that recipient's
  copy, and stays refused until the address comes off the send or the
  suppression is lifted. It reads like a per-recipient problem and is not, which
  is why it is worth its own type.

  The address and the reason stay in the message rather than becoming fields:
  the gateway sends them as prose, and parsing prose would break these clients
  the next time somebody rewords it.

- Go moves to **1.27**, from 1.21. The CI matrix tests the floor and `stable`,
  so a future release cannot break the build unnoticed. Because the `go`
  directive is >= 1.21, a consumer on an older toolchain fetches 1.27 rather
  than failing — unless they pin `GOTOOLCHAIN=local`, which is the one case
  where this is a hard requirement rather than an automatic upgrade.
- **`TriggerEvent` constants in both clients**, covering all twelve
  `WebhookTriggerEvent` values, checked against `testdata/webhook-events.json`
  which is generated from the proto. `WebhookEvent.Event` is now typed rather
  than a bare string.

  Four of the twelve are new in the gateway since this SDK last looked:
  `MAIL_HELD`, `MAIL_RELEASED`, `MAIL_QUARANTINE_REJECTED` and `MAIL_EXPIRED` —
  a filter rule quarantining a message and the three ways that hold ends. Note
  that `MAIL_REJECTED` is a provider refusing a send while
  `MAIL_QUARANTINE_REJECTED` is a person refusing a held one, and `MAIL_EXPIRED`
  means a review queue went unwatched rather than that a message was refused.

- **Proto drift is now checked rather than hoped for.**
  `scripts/check-proto-drift.sh` fetches the gateway's protos over https and
  diffs them against the copies here; a weekly workflow runs it, as does
  `check.sh`, and so does any push touching `proto/` or the generators. The
  enum fixtures are re-generated and compared too, so a hand-edited fixture is
  caught as its own kind of drift.

  It exists because going looking is not a control: twice the gateway moved and
  this repository found out only because somebody checked. It is on a schedule
  rather than in the pull request path deliberately — drift is not caused by the
  change under review, and failing unrelated pull requests is how a red check
  stops meaning anything.

  **It does not catch behaviour.** A filter rule quarantining a message changed
  what a send means with every proto byte-identical, and nothing here would have
  noticed. The gateway's `internal/sdkcontract` does catch that class of thing,
  and has run in its ordinary CI pass since 2026-09-04 — but against the
  *published* SDK, so `main` is unguarded until it is tagged, and only for Go.

- `proto/webhook.proto` joins the synced set, and `scripts/sync-proto.sh` copies
  it. It is the vocabulary a receiver matches on, so it is part of this SDK's
  contract.

### Changed

- **A rate limit may be the provider's, not only the tenant's.** The gateway
  now gives each provider its own send ceiling (panmail#60) and decides it
  together with the tenant's, so `RateLimitedError` /
  `RateLimitedException` covers both — and the refusal does not say which was
  hit. Nothing in the clients changed: it is the same `resource_exhausted` with
  the same `Retry-After`, and `RetryAfter` is correct for the combined
  decision. What it cannot tell a caller is that a different provider might have
  taken the message now. The backlog check is still the tenant's alone.

- **`docs/WIRE.md` now splits answers by refusal versus failure** rather than
  listing codes. That is the distinction that decides whether to retry, and only
  `unknown` means the gateway might succeed if asked again.

  This replaces a section added earlier the same day warning that `unknown`/500
  was ambiguous — it was, and the gateway has since given its refusals codes
  (panmail#58, from panmail#56). The warning was accurate for about six hours.

### Removed

- **The Node package.** `@gsoultan/panmail-sdk` was written and never
  published, and it will not be. A client one `fetch` call deep is not worth
  what npm would have cost: an account, a trusted-publishing bootstrap that
  needed a manual first publish from a laptop with 2FA before any release could
  run, a release pipeline, and a third place for the wire format to drift. From
  Node, POST the JSON yourself — the README's *Not using an SDK* section and
  `docs/WIRE.md` are the whole contract.

  **Nobody is broken by this.** The package never reached the registry, so
  there is no installed copy to strand.

  With it went the only manifest that carried a version, so the release
  workflow no longer compares a tag against one. It checks instead that a tag
  has a dated section in this file, which is now the only place that says what
  a version is. It runs after the tag exists and cannot stop one — a Go module
  version cannot be withdrawn once the proxy has served it — but it makes a tag
  with no release notes loud rather than silent.

## [0.1.0-rc.1] — 2026-09-02

The first release, in Go, PHP and Node.

A Java client existed during development and was removed before any release.
Publishing it meant Maven Central, which meant verifying the
`io.github.gsoultan` namespace with Sonatype — approval measured in days, for
one language out of four, while Go and PHP need no credentials at all and npm
needs one token. The cost was in the release path rather than in the code, and
it is in the git history if it is ever worth paying.

Tagged, but only Go and PHP reached a registry: npm refused the publish because
an automation token cannot write to a 2FA-enforced account. See 0.1.0-rc.2.
### Fixed

### Added

- **Webhook signature verification, in all three clients** — `VerifyWebhook`,
  `Panmail\Webhook::verify`, `verifyWebhook`. Delivery events arrive as a
  signed POST and nothing in the SDK could check one, so every receiver was
  writing its own HMAC or, more likely, not writing one.

  The scheme was read out of the gateway rather than invented: HMAC-SHA256 over
  `timestamp + "." + raw_body`, hex, prefixed `sha256=`. The timestamp is
  covered so a captured notification cannot be replayed later.

  Each client compares in constant time, checks the timestamp window in **both**
  directions, and **refuses a delivery carrying no signature** — which is the
  one that matters, because the gateway delivers a subscription with no secret
  unsigned rather than not delivering it, and accepting that would make the
  whole exercise decorative.

  `testdata/webhook-signatures.json` holds nine vectors computed independently
  in Python and checked against the gateway's own `sign()`; all three suites
  read them, so the three cannot drift on the one calculation where disagreeing
  means silently rejecting real deliveries. Verified by changing a single hex
  digit: Go, PHP and Node all fail.

- `docs/WIRE.md` documents the webhook contract — headers, envelope, the four
  things a verifier must do, and why the delivery id is what you deduplicate
  on. Closes #12.

### Security

- **A quadratic-backtracking regex trimmed the base URL's trailing slashes** in
  the Node client (`/\/+$/`). Anchored at
  the end but not the start, so on a URL that is mostly slashes the engine
  retries from every slash: 80,000 of them took 2.3 seconds in Node, against
  nothing for a loop. Found by CodeQL on its first run, and rated high. The base
  URL comes from whoever embeds the library rather than from a request, so this
  was unlikely rather than reachable — but Go and PHP were already doing it
  linearly with `TrimRight` and `rtrim`, so the other two now match.
- **`http://` is refused unless the host is loopback.** All four accepted
  plaintext to any host, which sends the tenant-wide API key in the clear.
  `localhost`, `127.0.0.0/8` and `::1` stay allowed so local development is
  unaffected; anything else must be `https`. A side effect worth having: the
  cloud metadata endpoint `http://169.254.169.254/` is now refused too.
- **A base URL carrying credentials is now refused by all three.** The URL
  travels into every error the client reports, and errors get logged. Node
  leaked a password that way: undici refuses such a URL, but by throwing a
  `TypeError` quoting the whole URL, which the client put in a
  `TransportError` message. Go redacted it and PHP accepted it silently —
  three different answers to one question. Userinfo is deprecated in RFC 3986
  for this exact reason.
- **The PHP client was vulnerable to CRLF header injection.** `CurlTransport`
  built each header line by joining the name and value with a colon, so a
  carriage return or newline in a caller-supplied header value ended the line
  early and everything after it became a header of its own. An application
  passing user-controlled data into a tracing or correlation header could have
  arbitrary headers added to its request. Reproduced against a real socket:
  `['X-Trace' => "abc\r\nX-Injected: yes"]` arrived at the server as two
  headers.

  Go and Node were not injectable — `net/http` and undici both refuse the
  value. All three now validate header names and values when the client is
  constructed, so the failure is the same shape, with the same type, at the
  same point, in every language.

- **The API key is no longer forwarded across an HTTP redirect.** The key
  travels in `X-API-Key`, and a custom header is not on any HTTP client's list
  of credentials to drop when a redirect crosses to another host — that list
  knows about `Authorization` and `Cookie`. Go's `http.Client` and Node's
  `fetch` both followed redirects by default and both forwarded the key to the
  new host. All three clients now refuse a redirect, including one built
  around a caller-supplied HTTP client.

### Fixed

- **PHP: a refusal whose `code` or `message` was structured rather than a
  string raised "Array to string conversion" twice and left the caller holding
  `panmail: Array: Array`.** `classify()` cast a `mixed` straight to string —
  the same hazard already guarded on the send-result path, missed on the
  refusal path. Found by PHPStan.
- **PHP: the `@param list<string>` on `Message`'s recipients was not true.**
  The signature takes any `array`, and `array_filter` — the ordinary way to
  drop one recipient — returns a non-list. `array_values` was already
  compensating; the annotation claimed a guarantee nothing enforced, which is
  what made the call look redundant.

- **Node: the timeout now covers the response body, not just the headers.**
  `fetch()` settles as soon as the response line arrives, and the abort timer
  was cleared at that point, so a gateway that sent headers and then stalled
  held the caller open with no bound at all.
- **Node and PHP: a response is bounded at 1 MiB,** as Go already was. A
  proxy error page where a send result was expected could otherwise be buffered
  whole.
- **PHP: a malformed response no longer escapes the documented exception
  hierarchy.** `JSON_THROW_ON_ERROR` raised a bare `JsonException`, which is
  not a `PanmailException`, so it slipped past every `catch` a caller wrote
  from the list in the docblock. A non-JSON or non-object body is now a
  `TransportException`, and an unencodable message an `InvalidMessageException`.
- **PHP: `curl_close()` removed.** It has had no effect since PHP 8.0 and is
  deprecated in 8.5, where it made the suite emit a deprecation.
- **Go: the `X-API-Key` header is now stripped from `WithHeader` case
  insensitively,** matching the other two clients.

### Added

- `docs/WIRE.md` has a section on delivery events, and says plainly that
  webhooks are not specified and not covered by the SDKs. `SECURITY.md` gained
  a "what the SDKs do not cover" section saying the same: with no signature
  scheme, a webhook endpoint is an unauthenticated write path, and an event
  should be confirmed against the `messageId` you stored at send time. Tracked
  in #12.
- **All fifteen of the gateway's event types are now exposed as `Status`
  constants**, in every client. Four were: `Pending`, `Sent`, `Delivered`,
  `Dropped`. `docs/WIRE.md` told readers they would see
  `EMAIL_EVENT_TYPE_BOUNCED` on the event stream, and no client had a constant
  for it — so anyone handling a bounce wrote the string by hand. Missing along
  with it: opened, clicked, the hard and soft bounce split, spam reports,
  unsubscribes, rejections, deferrals and complaints.
  `testdata/event-types.json` is generated from the proto by
  `scripts/sync-status.py` and asserted by all three suites, so the next value
  the gateway adds fails three test runs rather than none.
- **The thread-safety the docs promise is now tested.** Go's `Client` says
  "Safe for concurrent use" and nothing exercised a client from more than one
  goroutine. It now sends from eight under `-race`, which makes the claim
  enforceable rather than aspirational — verified by adding a write to the
  shared headers map, which the race detector catches immediately. Node reuses
  one client across fifty concurrent sends: not a data race there, but the
  headers object and endpoint are shared across every await.

  PHP has no equivalent and no such claim, so it has no such test.
- **Coverage is measured, and what it found is now tested.** Go was at 88.5%:
  `Error()` and `Unwrap()` on every refusal type at zero, and both
  `WithHTTPClient` and `WithTimeout` never exercised at all. `Unwrap` mattered
  most — Go is the only one of the four where the Connect code is not on the
  refusal itself, so unwrapping to `*APIError` is the documented way to reach
  it, and nothing held that. Now 98.4%, with the remainder three genuinely
  unreachable defensive branches.

  The same sweep found the documented `application/octet-stream` fallback
  untested in all three, and a non-JSON 200 untested in Node.

  PHP was 94.9%, including the guard that stops a `JsonException` escaping its
  own exception hierarchy, which had no test at all; now 99.1%.

  CI gates Go and PHP at 95%. Node reports coverage without a threshold,
  because bun enforces per file and the only floor that would pass is low
  enough to let line coverage fall seventeen points in silence.
- `scripts/check.sh` runs everything CI runs, for whichever of the three
  toolchains are installed, and lists what it skipped rather than letting a
  partial run look complete.
- `testdata/content-types.json`: the extension-to-content-type mapping all
  three clients guess from, written down once and read by all three suites. The
  four had already drifted on it — Go returned `text/csv; charset=utf-8` where
  the others returned `text/csv` — and a per-language test for one extension
  fixed that case without preventing the next. Changing the fixture now fails
  Go, PHP and Node together.
- CodeQL over Go and TypeScript, on every push and weekly, with the
  `security-and-quality` queries. PHP is not analysed by CodeQL, which is why
  PHPStan runs at `max` on the shipped PHP.
- Static analysis in CI: `golangci-lint` for Go and PHPStan for PHP, the latter
  at `max` on shipped code. Both earned their place on the first run.
- Node: `noUnusedLocals`, `noUnusedParameters`, `noImplicitOverride`,
  `noImplicitReturns` and `noFallthroughCasesInSwitch`. `noImplicitOverride`
  found `TransportError` shadowing the `cause` that `Error` has carried since
  ES2022 — it now says `override`, so a reader can tell it was deliberate.

- `LICENSE` — MIT, which the three package manifests already declared.
- `SECURITY.md`, `CONTRIBUTING.md`, this changelog, and `.editorconfig`.
- PHP: `CurlTransportTest` drives the default transport against a real server.
  It was the code path used in production and the only one with no coverage.
- A `composer.json` at the repository root, which is the only one Packagist
  reads. `php/composer.json` stays as the development definition, and
  `PackageDefinitionTest` fails if the two drift apart.
- Release automation: a `v*` tag publishes to npm with provenance, after
  checking the tag agrees with `node/package.json`. Go and PHP are served from
  the tag itself, by the module proxy and Packagist. The same workflow runs as
  a dry run from the Actions tab, so the publish path is exercised before a tag
  makes it irreversible.
- npm package metadata: `repository`, `homepage`, `bugs`, `author`,
  `sideEffects`, and a `prepublishOnly` build so a publish cannot ship a stale
  `dist/`.
- `bun.lock` is committed. CI installs with `--frozen-lockfile`, which without
  a lockfile silently resolved fresh versions on every run.
- CI: least-privilege `permissions`, cancellation of superseded runs, Go tested
  at the 1.21 floor go.mod declares, PHP at 8.4 and 8.5, and a build of the
  `dist/` that npm publishes.
- `.github/dependabot.yml`, watching the GitHub Actions most closely — they are
  the dependency with access to a release.
- Node: `consumer/` compiles against the published `dist/*.d.ts` with
  `skipLibCheck` off, which is the only check that sees the API as a consumer
  does — the ordinary typecheck reads `src/`. It caught that the declarations
  reference `fetch`, `Headers` and `ReadableStream`, ambient types the package
  does not ship; `@types/node` is now declared as an optional peer dependency
  rather than left to be discovered on install.
- Node: `smoke.mjs` runs the built package on a real Node across the range
  `engines` declares. The suite runs under bun, which is not Node — it has its
  own fetch, streams and globals — so nothing was checking that the package
  works on the runtime it promises. The script exercises the version-sensitive
  paths deliberately: global `fetch`, `ReadableStream.getReader`, `TextDecoder`
  and undici's handling of `redirect: 'error'`. Verified passing on 18.20.8.
