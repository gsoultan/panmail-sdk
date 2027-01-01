# The panmail wire contract

Everything an SDK does, written down — so you can do it without one.

There are three doors into a panmail gateway and they all end in the same
place: one `SendEmailUsecase`, which means the tenant's send rate, the backlog
ceiling, suppressions and the provider's allowed senders apply identically
whichever door you came through.

| Door | Use it when |
| --- | --- |
| **HTTP JSON** | Anything that can POST. This is what the SDKs speak. |
| **SMTP submission** | Your application already speaks SMTP and you would rather not change it. |
| **The dashboard** | A human is sending. |

---

## HTTP JSON

The gateway serves the [Connect protocol](https://connectrpc.com/docs/protocol),
whose JSON mode is an ordinary HTTP POST. No protobuf runtime required.

### The request

```
POST https://mail.example.com/panmail.v1.EmailService/SendEmail
Content-Type: application/json
X-API-Key: <your key>
```

> **Not `Authorization`.** That header carries a *dashboard session*. A key sent
> as a bearer token is rejected as a malformed session rather than as a bad key,
> which is a confusing way to learn you used the wrong header.

The key carries the tenant, so there is nothing else to configure. Create one in
**Settings → API Keys** with the `email:send` scope.

```json
{
  "providerId": "3f1c2b7a-0000-4000-8000-000000000001",
  "from": "noreply@example.com",
  "to": ["someone@example.org"],
  "cc": [],
  "bcc": [],
  "subject": "Your receipt",
  "bodyHtml": "<p>Thanks for your order.</p>",
  "bodyText": "Thanks for your order.",
  "templateId": "",
  "templateData": {},
  "attachments": [
    {
      "filename": "receipt.pdf",
      "contentType": "application/pdf",
      "content": "JVBERi0xLjQ="
    }
  ],
  "idempotencyKey": "order-1042/receipt",
  "replyTo": "",
  "inReplyTo": "",
  "references": [],
  "dispositionNotificationTo": "",
  "saveSentCopy": false
}
```

| Field | Notes |
| --- | --- |
| `providerId` | **Required.** The gateway will not guess which provider a message goes out through — the wrong guess is a message sent from the wrong domain. The ids are on the Email Providers page, or [listed over the same door](#listing-providers). |
| `from` | **Required.** Must be an address the provider is authorised to send as. |
| `to` / `cc` / `bcc` | At least one address across the three. |
| `bodyHtml` / `bodyText` | Send both when you can: the text part is what recipients with images off, screen readers and spam filters read. |
| `templateId` | Renders a stored template with `templateData` instead of the bodies. Subject comes from the template unless set here. |
| `templateData` | A plain JSON object (`google.protobuf.Struct` on the wire — JSON and nothing more). |
| `attachments[].content` | **base64.** It is a protobuf `bytes` field; raw bytes arrive as mojibake. |
| `attachments[].contentId` | Optional. Makes the attachment an inline part the HTML refers to as `cid:<contentId>`. Without angle brackets; printable ASCII, no spaces, at most 255 characters. |
| `replyTo` | Optional. Where replies go, when not `from`. |
| `inReplyTo` / `references` | Optional. Thread this message with earlier ones: the Message-ID being answered, and the conversation's Message-IDs oldest first. Each is `<left@right>` with the angle brackets, printable ASCII, at most 255 characters; at most 100 references. When they do not fit one header line the gateway keeps the first and the most recent. |
| `dispositionNotificationTo` | Optional. Asks for a read receipt at this address; the recipient's client decides whether to send one. |
| `saveSentCopy` | Optional. Files a copy in the sender's Sent folder as the tenant's Sent copies setting says; ignored when that is off. SMTP submission sets it. |
| `idempotencyKey` | Optional. Makes a repeated send safe — see [Idempotency keys](#idempotency-keys). At most 255 printable ASCII characters (`0x20`–`0x7E`). |

Field names are the protobuf JSON names. The gateway also accepts the
snake_case spellings (`provider_id`, `body_html`), but camelCase is what its own
web UI sends and so the better-travelled path.

The reply, threading, read-receipt, Sent-copy and `contentId` fields arrived
after gateway v2.0.0 (gsoultan/panmail#74 and #75). An older gateway discards
them without an error.

`body` and `isHtml` exist and are **deprecated** — use `bodyHtml` / `bodyText`.

### The response

`200 OK`:

```json
{ "messageId": "0193b2f1-...", "status": "EMAIL_EVENT_TYPE_PENDING" }
```

> **`PENDING` is not a promise of delivery.** A filter rule can quarantine a
> message for review, and the gateway answers that with the same `messageId` and
> the same `PENDING` status as an accepted one — byte for byte, with nothing in
> the response to tell them apart. A successful send means the gateway took
> responsibility for *deciding* what happens next, which is either delivering
> the message or putting it in front of a person. Subscribe to
> `WEBHOOK_TRIGGER_EVENT_MAIL_HELD` if that distinction matters, and to
> `MAIL_EXPIRED`, which is a hold nobody reviewed in time.

`messageId` identifies the message for the rest of its life — delivery events,
webhooks and the analytics pages are all keyed by it. Store it next to whatever
prompted the send.

`status` is an enum **name**, not a number (that is how protobuf JSON encodes
enums). A successful send is `EMAIL_EVENT_TYPE_PENDING`: the gateway has the
message on disk and will deliver it. Delivery is reported later. Other values
you may see on the event stream include `EMAIL_EVENT_TYPE_SENT`,
`EMAIL_EVENT_TYPE_DELIVERED`, `EMAIL_EVENT_TYPE_BOUNCED` and
`EMAIL_EVENT_TYPE_DROPPED`.

### Errors

Non-200 responses carry a Connect error envelope:

```json
{ "code": "resource_exhausted", "message": "..." }
```

| Code | HTTP | Meaning |
| --- | --- | --- |
| `invalid_argument` | 400 | The message was malformed. |
| `unauthenticated` | 401 | Key missing or rejected. |
| `permission_denied` | 403 | Key lacks the `email:send` scope. |
| `failed_precondition` | 400 | A recipient is on the tenant's suppression list. |
| `resource_exhausted` | 429 | **Two different things — see below.** |
| `already_exists` | 409 | The `idempotencyKey` was already used for a different request. |
| `aborted` | 409 | A concurrent send with the same `idempotencyKey` holds it; ask again. |
| `unknown` | 500 | Something failed rather than refused. Retry with backoff. |

#### A refusal is not a failure

The split worth internalising is not which code you got but which kind of answer
it is. A **refusal** is a decision: the same request is answered the same way
until somebody changes something, so retrying spends attempts on an answer that
cannot move. Only `unknown` means the gateway might succeed if asked again.

| Answer | Kind | What to do |
| --- | --- | --- |
| `invalid_argument` | refusal | Fix the request — the provider or template does not exist, or the template will not render against the data sent. Retrying never helps. |
| `unauthenticated`, `permission_denied` | refusal | Fix the key or its scopes. |
| `failed_precondition` | refusal | A recipient is suppressed. The **whole** message is refused, not just that recipient's copy. Remove the address from the send, or lift the suppression — see [Suppressions](#suppressions). |
| `resource_exhausted` | refusal | You are asking for more than you may have. The only one with a schedule attached, and only sometimes — see below. |
| `already_exists` | refusal | The key names a different message. Nothing was sent; choose keys that name what is being sent. |
| `aborted` | unknown outcome | Only for a keyed send racing another with the same key. Asking again with the same key returns the first message. |
| `unknown` | failure | Storage, a provider connection. Retry with backoff. |

Suppression is worth calling out because it is the one that reads like a
per-recipient problem and is not:

```json
{ "code": "failed_precondition",
  "message": "recipient bounced@example.net is suppressed: hard bounce" }
```

Nothing was sent to anybody. The SDKs give this its own type —
`SuppressedRecipientError`, `SuppressedRecipientException` — so a caller can act
on it without reading the message, though the address and the reason are only in
the message.

> This used to be worse, and recently. Before the gateway had codes for its
> refusals, everything except the two capacity ones arrived as `unknown` with a
> 500, so a suppressed address was indistinguishable from the gateway having
> broken — and a caller doing the obvious thing with a 500 retried it forever.

#### The one subtlety worth knowing

**Both capacity refusals answer `resource_exhausted` / 429.** That is
deliberate: they are the same answer to you — *you are asking for more than you
may have.* What separates them is the **`Retry-After` response header**:

| | `Retry-After` | What to do |
| --- | --- | --- |
| **Over the send rate** | **present**, in seconds | Safe to repeat after the delay. |
| **Backlog full** | **absent** | Do not retry on a timer. The queue clearing is not something you can schedule against, and retrying immediately makes the wait longer for everything already queued. Slow down, or stop. |

Every SDK in this repo keys off exactly that presence. If you write your own
client, key off it too.

"The send rate" is two rates. Each provider can have its own ceiling as well as
the tenant's, and the gateway decides both in one step so that a send one
provider refuses does not spend the tenant's allowance. The refusal does not
say which was hit. `Retry-After` is correct either way — it is how long until
the combined decision would allow the send — but it cannot tell you that a
different provider might have taken the message now.

The backlog check is the tenant's only. The outbox is shared by every provider,
so a per-provider rate says nothing about how deep it is.

#### Retrying

**Do not retry a send whose outcome you do not know — unless it carries an
idempotency key.** Without one, a retry after a timeout or a dropped
connection is a retry of a message that may already be on its way to the
recipient.

A *refusal* is different — the gateway said plainly it did not accept the
message — and is safe to repeat. The SDKs repeat a rate limit, and only when
asked; with a key, and only when asked, they also repeat an unknown outcome.

### Idempotency keys

The field is `string idempotency_key = 14` on `SendEmailRequest`, added by
gsoultan/panmail#72. A gateway older than that ignores it.

```json
{ "providerId": "…", "from": "…", "to": ["…"], "bodyText": "…",
  "idempotencyKey": "order-1042/receipt" }
```

The gateway remembers an accepted key, per tenant, for **24 hours**, together
with the message it accepted and a hash of the request:

| The same key arrives with… | Answer |
| --- | --- |
| the same request | `200`, the **original** `messageId`, status `EMAIL_EVENT_TYPE_PENDING`. Nothing new is queued. |
| a different request | `already_exists` / 409, `"idempotency key reused with a different request"`. Nothing is sent. |
| the same request, while the first is still being written | `aborted` / 409. Ask again; you will get the first message. |

Only acceptance is remembered. A refusal — a rate limit, a suppressed
recipient, an invalid request — stores nothing, so the next attempt with the
same key is decided afresh.

A key may instead travel in an `Idempotency-Key` header; sent in both places
and different, it is `invalid_argument`. The SDKs send only the field. Go's
`net/http` treats a request carrying that header as safe to resend and does so
by itself after a dropped connection, which would be a retry nobody counted.

Choose a key that names **what is being sent**, not the attempt: an order id
and the kind of mail, not a random value made per call. A key minted per
attempt makes every retry a new message.

> **A gateway that predates the key ignores it.** Connect's JSON decoding
> discards fields it does not know, so an older gateway accepts the send and
> forgets the key. The request looks the same either way; nothing in the
> response says the key was honoured. Retrying an unknown outcome is only
> safe against a gateway known to support keys, which is why the SDKs make it
> a separate opt-in.

What the SDKs do with a key:

- Send it as `idempotencyKey`, after checking the gateway's own rule (255
  printable ASCII characters) so a bad key fails before the round trip.
- Report `already_exists` on a send as its own type —
  `IdempotencyKeyConflictError`, `IdempotencyKeyConflictException`.
- With `WithTransportRetries(n)` / `transportRetries`, and only for a keyed
  send, repeat up to `n` times a send whose outcome is unknown: one that did
  not complete — a dropped connection, a timeout, a success cut off at the
  response bound — or was answered `aborted`. Each repeat waits first, 0.1 s
  doubling to at most 2 s. Go stops at the context's deadline. Every refusal,
  `unknown` included, is a known outcome and is not repeated this way.

### cURL

```bash
curl -X POST "https://mail.example.com/panmail.v1.EmailService/SendEmail" \
  -H "Content-Type: application/json" \
  -H "X-API-Key: $PANMAIL_API_KEY" \
  -d '{
    "providerId": "3f1c2b7a-0000-4000-8000-000000000001",
    "from": "noreply@example.com",
    "to": ["someone@example.org"],
    "subject": "Your receipt",
    "bodyText": "Thanks for your order."
  }'
```

---

## SMTP submission

For an application that already speaks SMTP. Same pipeline, same limits.

### Authentication

`AUTH PLAIN` / `AUTH LOGIN`, where:

- **password** — your API key
- **username** — the **provider UUID**

SMTP has no field for `provider_id`, and the gateway will not guess one, so it
is resolved in this order:

1. an `X-Panmail-Provider-Id` header on the message — stripped before sending
2. the **AUTH username**

Per-message routing therefore uses the header; a single-provider application can
just put the UUID in the username and forget about it.

### Bcc is the envelope, not a header

The envelope recipients (`RCPT TO`) and the header recipients are different
lists, and the difference **is** the Bcc. The gateway computes
`envelope − (To ∪ Cc)` and treats the remainder as blind.

So: put every recipient in `RCPT TO`, and put only `To`/`Cc` in the message
headers. Writing a `Bcc:` header instead exposes every blind address to every
recipient. Libraries that model the envelope for you — PHPMailer, Jakarta Mail —
get this right on their own; Go's `net/smtp` hands you both lists and lets you
get it wrong.

### Reply codes

| Code | Enhanced | Meaning |
| --- | --- | --- |
| `451` | policy refusal | Over the send rate. The delay is in the text — SMTP has no `Retry-After`. |
| `452` | no storage | Backlog full. Includes the pending count. |
| `451` | temp failure | Anything the gateway could not classify. Deliberately temporary: an unknown error should not make a sender discard the message. |
| `501` | — | Bad arguments. |
| `535` | — | Authentication failed. |
| `550` | — | Not authorised — for instance a `From` outside the provider's allowed senders. |

---

## Delivery events and webhooks

Everything above is the *send*. What happens to a message afterwards is
reported separately, keyed by the `messageId` a send returned, as one of the
values of `EmailEventType` in
[`event.proto`](../proto/panmail/v1/event.proto) — fifteen of them, from
`EMAIL_EVENT_TYPE_SENT` through the hard and soft bounce split to
`EMAIL_EVENT_TYPE_COMPLAINED`. The SDKs expose all fifteen as constants so a
receiver can compare against them rather than spell them out.

Those events reach your application as an HTTP POST to a URL you register.

### The request

```
POST https://your-app.example.com/hooks/panmail
Content-Type: application/json
X-Panmail-Event: WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED
X-Panmail-Delivery: 0193b2f1-...
X-Panmail-Timestamp: 1700000000
X-Panmail-Signature: sha256=7efcc11dba053daf...
```

| Header | What it is |
| --- | --- |
| `X-Panmail-Event` | A `WebhookTriggerEvent` name, verbatim — `WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED`. **Not** a dotted `mail.bounced`, and **not** an `EMAIL_EVENT_TYPE_*` value. Lets you route without parsing the body. |
| `X-Panmail-Delivery` | Stable across retries of the same notification. This is what you deduplicate on. |
| `X-Panmail-Timestamp` | Unix seconds. The second half of what is signed. |
| `X-Panmail-Signature` | `sha256=` followed by the HMAC, hex encoded. |

The body is an envelope with the event-specific payload inside it:

```json
{
  "event": "WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED",
  "tenant_id": "3f1c2b7a-0000-4000-8000-000000000001",
  "timestamp": 1700000000,
  "data": {
    "id": "0193b2f1-…",
    "tenant_id": "3f1c2b7a-…",
    "provider_id": "3f1c2b7a-…",
    "provider_name": "Production SES",
    "message_id": "0193b2f1-…",
    "type": 6,
    "recipient": "gone@example.org",
    "subject": "Your receipt",
    "timestamp": "2026-09-01T10:00:02.123456789Z",
    "metadata": { "smtp_code": "550" },
    "error_message": "550 5.1.1 mailbox unknown"
  }
}
```

### The payloads

The gateway builds the envelope and its `data` with Go's `encoding/json`, not
protobuf JSON, so the payloads follow the gateway's **Go struct tags** rather
than the protos: field names are `snake_case`, a delivery event's `type` is
the `EmailEventType` **number** (`6` is `HARD_BOUNCE`), and an inbound
message's timestamp is `{"seconds": …, "nanos": …}`. None of this is in a
proto, so the drift check cannot see it change.
[`testdata/webhook-payloads.json`](../testdata/webhook-payloads.json) holds
one body of each shape, byte for byte as the gateway built it.

| Events | `data` | Fields |
| --- | --- | --- |
| `MAIL_SENT`, `MAIL_DELIVERED`, `MAIL_OPENED`, `MAIL_CLICKED`, `MAIL_BOUNCED`, `MAIL_REJECTED` | a delivery event | `id`, `tenant_id`, `provider_id`, `provider_name`, `message_id`, `type` (number), `recipient`, `subject`, `timestamp` (RFC 3339), `metadata` (object or `null`), `error_message` |
| `MAIL_HELD` | a hold | `id` (the review-queue id), `direction` (`outbound`/`inbound`), `message_id`¹, `rule_id`¹, `rule_name`, `from`, `recipients`, `subject`, `size_bytes`, `attachment_count`, `attachment_names`¹, `matched` (`field`, `operator`, `values`¹, `header`¹, `number`¹), `held_at`, `expires_at`¹ |
| `MAIL_RELEASED`, `MAIL_QUARANTINE_REJECTED`, `MAIL_EXPIRED` | how a hold ended | `id`, `direction`, `message_id`¹, `rule_id`¹, `rule_name`, `from`, `recipients`, `subject`, `held_at`, `decided_at`, `reviewed_by`¹, `note`¹ — no reviewer on an expiry |
| `MAIL_INBOUND` | an inbound message | `id`¹, `tenant_id`¹, `from`¹, `to`¹, `subject`¹, `body_html`¹, `body_text`¹, `timestamp` (`{seconds, nanos}`)¹, `headers`¹ |
| `PUSH_ACCEPTED`, `PUSH_RETRYING`, `PUSH_FAILED`, `PUSH_TOKEN_INVALID` | one push to one target | `message_id`, `delivery_id`, `provider_id`, `recipient_id`¹, `target_kind` (`TOKEN`/`TOPIC`/`CONDITION`), `token`¹ (the **full** device token), `topic`¹, `condition`¹, `target_display`, `platform`¹ (`ANDROID`/`IOS`/`WEB`), `outcome` (short form, `ACCEPTED`), `attempts`, `error_code`¹, `error_message`¹, `blame`¹, `fcm_message_id`¹, `next_attempt_at`¹ (Unix seconds), `skipped_known_invalid`¹, `metadata`¹ |
| `WHATSAPP_ACCEPTED`, `WHATSAPP_FAILED`, `WHATSAPP_STATUS` | one WhatsApp send, or one number of it | `message_id`, `delivery_id`¹, `provider_id`, `mode` (`DIRECT`/`BULK`), `template_name`¹, `to_number`¹, `to_name`¹, `recipients`¹ (a bulk send's count), `outcome` (short form, `ACCEPTED`), `status`¹ (short form, `READ`), `broadcast_id`¹, `whatsapp_message_id`¹, `attempts`¹, `error_message`¹, `metadata`¹ |
| `WHATSAPP_MESSAGE_RECEIVED` | a customer writing in | `provider_id`, `conversation_id`, `message_id`, `room_id`¹, `from`, `name`¹, `type` (`text`, `image`, …), `text`¹, `media_url`¹, `reply_before`¹ (Unix seconds), `received_at` (Unix seconds) |
| `WHATSAPP_TEMPLATE_STATUS` | WhatsApp's review of a template | `provider_id`, `template_id`, `name`, `language`, `category`¹, `status` (`APPROVED`, `REJECTED`, …) |
| `TELEGRAM_SENT`, `TELEGRAM_FAILED` | one chat of a Telegram send | `message_id`, `delivery_id`, `bot_id`, `chat_id` (a string), `chat_name`¹, `type` (`text`, `photo`, …), `outcome` (short form, `SENT`), `failure`¹ (short form, `BLOCKED`), `telegram_message_id`¹, `attempts`¹, `error_message`¹, `metadata`¹ |
| `TELEGRAM_MESSAGE_RECEIVED` | someone writing to a bot, an edit, or a button press | `bot_id`, `conversation_id`, `message_id`, `chat_id`, `chat_type` (`private`/`group`/`supergroup`/`channel`), `chat_title`¹, `from_id`¹, `from_name`¹, `from_username`¹, `type` (`text`, `photo`, `document`, …, or `callback`), `text`¹, `callback_data`¹, `telegram_message_id`¹, `reply_to_message_id`¹, `has_file`¹, `file_name`¹, `mime_type`¹, `edited`¹, `received_at` (Unix seconds) |
| `TELEGRAM_CHAT_STATUS` | the bot's standing in a chat | `bot_id`, `conversation_id`, `chat_id`, `chat_type`, `chat_title`¹, `old_status`¹, `new_status` (`member`, `kicked`, `left`, …), `blocked`, `by_id`¹, `by_name`¹, `changed_at` (Unix seconds) |
| `PROVIDER_UNHEALTHY`, `PROVIDER_RECOVERED` | a push or WhatsApp provider's, or a Telegram bot's, health | `provider_id`, `provider_name`, `channel` (`PUSH`/`WHATSAPP`/`TELEGRAM`), `health` (`HEALTHY`/`UNHEALTHY`), `since` (Unix seconds), `reason`¹ |

¹ Left out when empty.

The trigger is coarser than the event: `MAIL_BOUNCED` fires for `BOUNCED`,
`HARD_BOUNCE` and `SOFT_BOUNCE`, and `MAIL_REJECTED` for `REJECTED` and
`DROPPED`. Read `type` for which.

A hold and its outcome carry no body and no attachment content. An inbound
message carries both bodies.

A push payload spells its `outcome` and `platform` **short**: `ACCEPTED`, not
`PUSH_OUTCOME_ACCEPTED`. The SDKs turn them into the full names, the same ones
a push response carries, so one constant compares against both.
`PUSH_DELIVERED` is in the enum and never sent: FCM reports nothing after it
accepts a push.

A WhatsApp payload does the same with its `mode`, `outcome` and `status`:
`DIRECT`, `ACCEPTED`, `READ`. The SDKs turn them into the full names
(`WHATS_APP_SEND_MODE_DIRECT`, `WHATS_APP_OUTCOME_ACCEPTED`,
`WHATS_APP_STATUS_READ`). A bulk send's `WHATSAPP_ACCEPTED` and
`WHATSAPP_FAILED` are about the whole broadcast, so they carry `recipients`
and no `delivery_id` or `to_number`.

A Telegram payload spells its `outcome` and `failure` short too (`SENT`,
`BLOCKED`); the SDKs turn them into `TELEGRAM_OUTCOME_SENT` and
`TELEGRAM_FAILURE_BLOCKED`. A sent one has no `failure`, which reads as
`TELEGRAM_FAILURE_UNSPECIFIED`. A button press is a `TELEGRAM_MESSAGE_RECEIVED`
of `type` `callback`, its button's data in `callback_data` and the message the
button was under in `telegram_message_id`.

### The event vocabulary

The `event` field and the `X-Panmail-Event` header both carry a value of
[`WebhookTriggerEvent`](../proto/panmail/v1/webhook.proto), spelled exactly as
the enum spells it. The gateway dispatches with `event.String()`, so there is no
translation step and no dotted form:

```
WEBHOOK_TRIGGER_EVENT_MAIL_SENT       WEBHOOK_TRIGGER_EVENT_MAIL_HELD
WEBHOOK_TRIGGER_EVENT_MAIL_DELIVERED  WEBHOOK_TRIGGER_EVENT_MAIL_RELEASED
WEBHOOK_TRIGGER_EVENT_MAIL_OPENED     WEBHOOK_TRIGGER_EVENT_MAIL_QUARANTINE_REJECTED
WEBHOOK_TRIGGER_EVENT_MAIL_CLICKED    WEBHOOK_TRIGGER_EVENT_MAIL_EXPIRED
WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED    WEBHOOK_TRIGGER_EVENT_MAIL_INBOUND
WEBHOOK_TRIGGER_EVENT_MAIL_REJECTED   WEBHOOK_TRIGGER_EVENT_UNSPECIFIED

WEBHOOK_TRIGGER_EVENT_PUSH_ACCEPTED   WEBHOOK_TRIGGER_EVENT_PUSH_TOKEN_INVALID
WEBHOOK_TRIGGER_EVENT_PUSH_DELIVERED  WEBHOOK_TRIGGER_EVENT_PROVIDER_UNHEALTHY
WEBHOOK_TRIGGER_EVENT_PUSH_RETRYING   WEBHOOK_TRIGGER_EVENT_PROVIDER_RECOVERED
WEBHOOK_TRIGGER_EVENT_PUSH_FAILED

WEBHOOK_TRIGGER_EVENT_WHATSAPP_ACCEPTED  WEBHOOK_TRIGGER_EVENT_WHATSAPP_MESSAGE_RECEIVED
WEBHOOK_TRIGGER_EVENT_WHATSAPP_FAILED    WEBHOOK_TRIGGER_EVENT_WHATSAPP_TEMPLATE_STATUS
WEBHOOK_TRIGGER_EVENT_WHATSAPP_STATUS

WEBHOOK_TRIGGER_EVENT_TELEGRAM_SENT    WEBHOOK_TRIGGER_EVENT_TELEGRAM_MESSAGE_RECEIVED
WEBHOOK_TRIGGER_EVENT_TELEGRAM_FAILED  WEBHOOK_TRIGGER_EVENT_TELEGRAM_CHAT_STATUS
```

> **Do not match on `mail.bounced`.** Dotted names appear in the gateway's own
> tests, where they are arbitrary strings handed to a `string` parameter, and it
> is an easy mistake to read one as the vocabulary. A handler matching a dotted
> name compiles, runs, and never fires — which is the worst way to be wrong,
> because nothing reports it.

Two of these are easy to confuse and mean opposite things.
`MAIL_REJECTED` is a *provider* refusing a send, reported by the delivery
pipeline. `MAIL_QUARANTINE_REJECTED` is a *person* refusing a message a filter
rule held. A subscriber acting on "rejected" needs to know which it received.

`MAIL_EXPIRED` is the one worth alerting on: a held message hit its retention
deadline with nobody having decided. It does not say a message was refused, it
says a review queue went unwatched.

`PUSH_TOKEN_INVALID` is the one a push sender must act on: the device token is
dead (the app was uninstalled, or the token rotated), the payload carries the
whole token, and the gateway will not send to it again. Delete it where you
keep it. `PROVIDER_UNHEALTHY` means a provider's credentials keep failing; its
pushes, WhatsApp sends and Telegram sends wait rather than fail until `PROVIDER_RECOVERED`;
`channel` says which kind of provider it is (`PUSH`, `WHATSAPP` or `TELEGRAM`,
where the provider is a bot).

`WHATSAPP_MESSAGE_RECEIVED` is the one a WhatsApp receiver answers: a free-text
reply is allowed until its `reply_before`, which is WhatsApp's 24-hour window.
After that only a template can reach the number.

`TELEGRAM_CHAT_STATUS` with `blocked` true is the one a Telegram sender acts
on: the person blocked the bot, or a group removed it, and sends to that chat
fail as `BLOCKED` until they press Start again or add it back.

The SDKs expose all twenty-eight — `panmail.TriggerEventMailHeld`,
`TriggerEvent::MAIL_HELD` — checked against
[`testdata/webhook-events.json`](../testdata/webhook-events.json), which is
generated from the proto.

### Verifying it

```
signature = "sha256=" + hex(HMAC_SHA256(secret, timestamp + "." + raw_body))
```

The timestamp is inside the signed material, not just alongside it. Signing the
body alone would mean a notification captured once could be replayed forever
against the same signature; with the timestamp covered, a receiver checks it is
recent and the signature proves it was not moved.

Four things a verifier has to do, and each of them matters:

1. **Compare in constant time.** A byte-by-byte comparison that returns early
   tells an attacker how much of a guess was right.
2. **Check the timestamp is recent, in both directions.** Only checking the
   past lets a forged future timestamp keep a capture valid indefinitely. Five
   minutes is a reasonable window; wider is weaker.
3. **Use the bytes as they arrived.** The signature covers what was sent, down
   to key order and whitespace. Re-serialising a parsed payload will not
   verify — read the raw body first and decode afterwards.
4. **Refuse a delivery with no signature.** A subscription with no secret is
   delivered *unsigned* rather than not delivered, so this is a real request
   arriving at a real endpoint. Accepting it makes the whole exercise
   decorative. Set a secret on the subscription.

The SDKs do all four:

```go
event, err := panmail.VerifyWebhook(secret, r.Header, body)
```
```php
$event = Panmail\Webhook::verify($secret, getallheaders(), file_get_contents('php://input'));
```

[`testdata/webhook-signatures.json`](../testdata/webhook-signatures.json) holds
known-good vectors if you are implementing this yourself.

### Typed payloads

`ParseWebhook` in Go and `Webhook::parse` in PHP verify exactly as above, then
decode `data` by the event: `MailEvent`, `MailHeld`, `MailHoldOutcome`,
`InboundMail`, `PushEvent`, `PushProviderHealth`, `WhatsAppEvent`,
`WhatsAppInbound`, `WhatsAppTemplateStatus`, `TelegramEvent`,
`TelegramInbound` or `TelegramChatStatus`. A delivery event's `type`
number comes back as its `Status` name, an inbound timestamp is read in either
form, a push's short `outcome` and `platform` come back as `PushOutcome` and
`PushPlatform` names, a WhatsApp payload's short forms come back as
`WhatsAppMode`, `WhatsAppOutcome` and `WhatsAppStatus` names, a Telegram
payload's as `TelegramOutcome` and `TelegramFailure` names, and Unix seconds
come back as times. `PROVIDER_*` decodes to `PushProviderHealth` for every
channel.

- **An event they have no type for is not refused.** It comes back verified,
  with no payload and the raw data alongside. The gateway adds events, and a
  receiver that refuses one gets it retried until the gateway gives up.
- **A known event whose data is the wrong shape is refused** with the webhook
  error, naming the event. It was signed, so it is the format moving, not an
  attack — but a payload decoded halfway hands back zero values nobody can
  tell from real ones. A field may be absent or `null`; one that is present
  must be the type the gateway writes.

```go
parsed, err := panmail.ParseWebhook(secret, r.Header, body)
if bounce, ok := parsed.Payload.(*panmail.MailEvent); ok && bounce.Type == panmail.StatusHardBounce { … }
```
```php
$parsed = Panmail\Webhook::parse($secret, getallheaders(), file_get_contents('php://input'));
if ($parsed->payload instanceof Panmail\MailEvent && $parsed->payload->type === Panmail\Status::HARD_BOUNCE) { … }
```

### Retries, and why you need the delivery id

The gateway retries a delivery that fails, backing off, and treats a 4xx other
than 408 and 429 as a permanent refusal — it has looked at your response and
believed you. `X-Panmail-Delivery` is stable across every retry of the same
notification, so store it and ignore a repeat. Without that, a bounce handler
that suppresses an address will suppress it several times, and one that issues
a refund will issue several.

---

## Listing providers

Every send names a provider. The ids are on the dashboard's Email Providers
page, and the procedure that page reads them from takes an API key too.

### The request

```
POST https://mail.example.com/panmail.v1.EmailProviderService/ListEmailProviders
Content-Type: application/json
X-API-Key: <your key>
```

The key needs the **`providers:read`** scope, which no key gets by default. One
minted for sending holds `email:send` alone and is refused with
`permission_denied`: `api key is missing the "providers:read" scope`.

```json
{ "pageSize": 50, "pageToken": "NTA=", "name": "prod", "type": "PROVIDER_TYPE_SMTP" }
```

| Field | Notes |
| --- | --- |
| `pageSize` | Zero or absent is 20. There is no maximum. |
| `pageToken` | The previous page's `nextPageToken`; absent for the first page. Treat it as opaque. |
| `name` | Keeps providers whose name **contains** it, ignoring case — a search, not a lookup. The gateway matches it with SQL `LIKE` and does not escape it, so `%` and `_` are wildcards. |
| `type` | Keeps one `ProviderType`, by enum name. Absent is every type. |

> **A misspelt `type` is not refused. It is ignored.** Connect decodes JSON with
> unknown values discarded, and that includes an enum name it does not know:
> `"type": "SMTP"` arrives as no filter at all, and the answer is every
> provider. Spell the name in full, and check the types that come back — the
> SDKs do the second for you.

### The response

`200 OK`:

```json
{
  "providers": [
    {
      "id": "3f1c2b7a-0000-4000-8000-000000000001",
      "name": "Production SES",
      "type": "PROVIDER_TYPE_SES",
      "allowedSenders": ["*@example.com", "billing@example.org"],
      "sendRatePerMinute": 600,
      "sendBurst": 100,
      "createTime": "2026-09-01T10:00:00Z",
      "updateTime": "2026-09-01T10:00:00Z",
      "tenantId": "…",
      "ses": { "region": "eu-west-1", "accessKey": "AKIA…" }
    }
  ],
  "nextPageToken": "NTA="
}
```

Newest first. `nextPageToken` is absent on the last page — and present on any
full page, even when nothing follows it, so a list that is an exact multiple of
`pageSize` ends with one empty page.

`allowedSenders` are the From addresses the provider will send as. Each entry
is an exact address (`billing@example.org`) or a whole domain
(`*@example.com`), lower case. Matching ignores case and the display name, and
a domain entry does not admit its subdomains: `*@example.com` does not admit
`ops@mail.example.com`. Empty, or absent, means the operator has not restricted
the provider.

`type` is an enum name, with one exception. A stored value the enum has no
name for is written as a bare number — that is how protobuf JSON encodes one —
and `provider_type.proto` reserves 2 to 5 because old rows may still carry them.
A client that insists on a string fails the whole list on one such row.

`PROVIDER_TYPE_IMAP` and `PROVIDER_TYPE_POP3` providers are listed too. They are
mailboxes inbound mail is read from, and the gateway passes over them when it
picks a provider to send through.

**No credential is in it.** The gateway clears every password, API key, secret
key, token and DKIM private key before answering, and never returns a webhook
secret. What remains is configuration — host, username, region, the SES access
key id, the OAuth client id — which a `providers:read` key can therefore read.
The SDKs decode `id`, `name`, `type` and `allowedSenders` and nothing else: not
because the rest is secret, but because a sender needs none of it.

### Paging is by offset

A page token is an offset, base64 encoded. A provider created while you page
moves every row down by one, so the last provider of one page comes back first
on the next. One deleted moves them up, and the provider that slides across the
boundary is on neither page. Both need the list to span pages and to change
while it is read.

An unreadable token is not refused: the gateway starts again from the top.

### What the SDKs add

`ListProviders` in Go and `listProviders` in PHP return the whole list from one
call, because providers are configuration rather than a feed:

- Pages of 50, followed to the end, each provider returned once.
- The types re-checked against the one asked for, so a filter the gateway
  ignored still filters.
- A page token seen twice, or more than 200 pages — 10,000 providers — is an
  error rather than a list. A list cut short that looks complete is how a caller
  concludes a provider does not exist.
- No retries and no cache. Listing changes nothing, so calling again is always
  safe, and how stale a list may be is the caller's to decide.

---

## Reading a message's events

What became of a message is on the same door as sending it.

### The request

```
POST https://mail.example.com/panmail.v1.EventService/ListEvents
Content-Type: application/json
X-API-Key: <your key>
```

The key needs the **`events:read`** scope, which no key gets by default; a
sending key is refused with `permission_denied`. `events:read` reads every
message's delivery history in the tenant, recipients included.

```json
{ "pageSize": 100, "messageId": "0193b2f1-...", "pageToken": "…" }
```

| Field | Notes |
| --- | --- |
| `messageId` | The id a send returned. **An empty or absent one is no filter**: the answer is every event in the tenant. |
| `pageSize` | Zero or absent is 50. The PostgreSQL store caps it at 500. |
| `pageToken` | The previous page's `nextPageToken`. Opaque, and not the same shape on the two stores. |

`ListEventsRequest` also filters by recipient, type, subject and time, and
`latestOnly` keeps the newest event per message and recipient. The SDKs use
`messageId` alone.

### The response

```json
{
  "events": [
    {
      "id": "…",
      "tenantId": "…",
      "providerId": "3f1c2b7a-…",
      "providerName": "Production SES",
      "messageId": "0193b2f1-...",
      "type": "EMAIL_EVENT_TYPE_HARD_BOUNCE",
      "recipient": "gone@example.org",
      "subject": "Your receipt",
      "timestamp": "2026-09-01T10:00:02.123456789Z",
      "metadata": { "…": "…" },
      "errorMessage": "550 5.1.1 mailbox unknown"
    }
  ],
  "nextPageToken": "…"
}
```

One event per thing that happened, per recipient. `type` is an
`EmailEventType` name — or a bare number for a value the enum has no name for,
as with provider types. `timestamp` is RFC 3339 with up to nine fractional
digits. `errorMessage` is the provider's or the gateway's explanation, where
there is one.

**The order depends on the store.** PostgreSQL answers newest first; the Pebble
store groups by recipient, newest first within each. An unknown `messageId` is
an empty list, not an error.

### What the SDKs add

`MessageEvents` in Go and `messageEvents` in PHP return a message's whole
history from one call:

- An empty message id is refused before anything is sent.
- Pages of 100, followed to the end, each event returned once, **sorted oldest
  first** — the gateway's order kept between events in the same instant.
- A page token seen twice, or more than 50 pages — 5,000 events for one
  message — is an error rather than a history.
- `id`, `messageId`, `type`, `recipient`, `timestamp`, `providerId` and
  `errorMessage` (as `Reason` / `reason`) are decoded; the subject, provider
  name, tenant and `metadata` are not. The metadata is a provider's own
  vocabulary, with no shape the gateway promises.
- No retries. Reading changes nothing, so calling again is always safe.

### What the provider answered

`GetEvent` (`{"id": "<event id>", "omitMessage": true}`, scope
**`events:read`**) answers with the event, and with `responses`: the last thing
the mail provider said about that recipient's copy of the message.

```json
{
  "event": {"id": "…", "messageId": "…"},
  "responses": [
    {
      "kind": "PROVIDER_RESPONSE_KIND_SEND",
      "source": "Postmark",
      "httpStatus": 200,
      "body": "{\"MessageID\":\"883953f4\",\"ErrorCode\":0,\"Message\":\"OK\"}",
      "at": "2026-12-31T08:35:41Z"
    }
  ]
}
```

The same `responses` is on each delivery of `GetPushMessage`,
`GetWhatsAppMessage` and `GetTelegramMessage`, and on the message itself for a
bulk WhatsApp send. Sends and webhooks never carry it.

| field | |
| --- | --- |
| `kind` | `PROVIDER_RESPONSE_KIND_SEND` is the answer to the send; `PROVIDER_RESPONSE_KIND_DELIVERY` is what the provider later said became of it, for email and WhatsApp. At most one of each, the newest. |
| `source` | Who answered: `Qontak`, `Meta`, `Twilio`, `Telegram`, `FCM`, `SMTP`, `SendGrid`, `Postmark`, `Mailgun`, `SES`. |
| `via` | How a delivery result came: `webhook` or `broadcast log`. Absent for a send. |
| `httpStatus` | The HTTP status, or the SMTP reply code. Absent for a webhook. |
| `body` | A **string**: the provider's JSON as it came, or plain text from one that answers in text. Tokens and secrets read `[hidden]`, and a body over 16 KiB is cut, so it need not parse. |
| `at` | When it came. |

The body's shape is the provider's and not part of this contract. Decide from
`outcome`, `status` and the event's `type`; show or log `body`.

Without `omitMessage`, `GetEvent` also returns the stored email with its
attachments, which can be far larger than the 1 MiB the SDKs read. A gateway
older than the field ignores it and has no `responses`.

`EventResponses` / `eventResponses` takes an event id from `MessageEvents` and
returns the list; an empty id is refused before anything is sent. The reads of
a push, a WhatsApp send and a Telegram send decode `responses` on each delivery.

---

## Suppressions

The list that turns a send into `failed_precondition`. Two procedures on it
are worth a sender's while: is this address on it, and take it off.

```
POST https://mail.example.com/panmail.v1.SuppressionService/CheckSuppression
POST https://mail.example.com/panmail.v1.SuppressionService/RemoveSuppression
Content-Type: application/json
X-API-Key: <your key>
```

Both take the address and nothing else:

```json
{ "email": "Bounced <bounced@example.net>" }
```

| Procedure | Scope | Answer |
| --- | --- | --- |
| `CheckSuppression` | **`suppressions:read`** | `{ "isSuppressed": true, "reason": "hard bounce" }`, or `{}` for an address not on the list — protobuf JSON leaves `false` and `""` out. |
| `RemoveSuppression` | **`suppressions:write`** | `{}`. Removing an address that is not on the list succeeds too, so a removal is safe to repeat. |

No key has either scope by default. `suppressions:write` also lets a key add
and import suppressions.

The gateway compares **mailboxes, not strings**: it reduces an address to its
bare lowercased form before it looks, so `Alice <Alice@Example.COM>` and
`alice@example.com` are one entry. An empty address is answered "not
suppressed" by the check and refused with `invalid_argument` by the removal;
the SDKs refuse it before sending.

A removal is not undone by anything but the next bounce or complaint, and the
address was usually put there by one. Mailing it again without that reason
having gone away is how a sending reputation is spent: check the reason first.

The SDKs: `CheckSuppression` / `checkSuppression` and `RemoveSuppression` /
`removeSuppression`. Neither retries. A `failed_precondition` here is a plain
refusal, not a suppressed recipient.

---

## Readiness

Whether the gateway can serve right now. It is a plain HTTP route beside the
procedures, not a Connect procedure, so it has no proto and no error envelope.

```
GET https://mail.example.com/readyz
```

No key: it is unauthenticated, because a load balancer has to reach it. The
gateway answers on any method; the SDKs send `POST` with an empty body,
because the PHP client's `Transport` only sends POST and changing that would
break every custom transport.

| Answer | Meaning |
| --- | --- |
| `200 {"status":"ready"}` | It can serve. |
| `503 {"failed":["database"],"status":"not ready"}` | A dependency's check failed; `failed` names each, sorted. |
| `503 {"status":"shutting down"}` | The instance is draining before it stops. |

The gateway caches its answer for a second and runs concurrent checks as one,
so asking more often than that reaches nothing. A not-ready instance recovers
on its own once the dependency does.

Beside it is `/healthz`, liveness: `200 OK` while the process runs, checking
nothing external on purpose. It is for an orchestrator deciding whether to
restart the process, and the SDKs do not call it.

The SDKs: `Ready` / `ready()`. A `503` carrying a `status` is
`NotReadyError` / `NotReadyException`; any other non-200 is a plain
`APIError` / `ApiException`, never an auth error, since no key was sent; a
`200` whose body is not `"status":"ready"` is an error too, because a gateway
too old to have the route, or a proxy serving a web app on every path, answers
`200` with a page. The answer is read to 64 KiB at most. Nothing is retried.

---

## Sending a push

Push notifications go through Firebase Cloud Messaging, from a push provider
configured on the gateway (its service account stays there). The send is its
own procedure, with its own key scope and its own refusals.

### The request

```
POST https://mail.example.com/panmail.v1.PushService/SendPush
Content-Type: application/json
X-API-Key: <your key>
```

The key needs **`push:send`**, which no key gets by default.

```json
{
  "providerId": "3f1c2b7a-…",
  "idempotencyKey": "order-1042/shipped",
  "recipientId": "user-42",
  "devices": [{ "token": "fcm-token-…", "platform": "PUSH_PLATFORM_ANDROID" }],
  "title": "Your order shipped",
  "body": "It arrives Thursday.",
  "imageUrl": "https://cdn.example.com/parcel.png",
  "sound": "default",
  "data": { "order": "1042" },
  "metadata": { "order": "1042" }
}
```

| Field | Notes |
| --- | --- |
| `providerId` | Required: the push provider to send through. |
| `idempotencyKey` | **Required**, at most 200 bytes. A repeat with the same key and the same request answers with the first send and `"duplicate": true`; the same key with a different request is `already_exists`. |
| `devices`, `topic`, `condition` | The target, **exactly one** of: device tokens (each with the platform it is for), a topic, or a condition. A token the gateway already knows is dead is not sent to; its delivery comes back `PUSH_OUTCOME_INVALID_TOKEN` at once with `skippedKnownInvalid`. |
| `title`, `body`, `imageUrl`, `sound`, `androidChannelId` | What the device shows. A picture is a URL FCM fetches, not bytes in the request. |
| `data`, `attachments` | String data for the app, and attachments (`name`, `url`, `mimeType`, `sizeBytes`) for it to fetch: each needs an https `url`, and the gateway puts them in `data` under the key `attachments`, which `data` may then not use itself. `sizeBytes` is an int64, a string in protobuf JSON. |
| `collapseKey`, `ttlSeconds`, `androidPriority` | Passed to FCM. Zero takes the provider's defaults. |
| `metadata` | Yours: echoed back in every push webhook for this message. |

### The response

```json
{
  "messageId": "0193b2f1-…",
  "deliveries": [
    {
      "id": "0193b2f1-…",
      "messageId": "0193b2f1-…",
      "providerId": "3f1c2b7a-…",
      "targetKind": "PUSH_TARGET_KIND_TOKEN",
      "targetDisplay": "fcm-toke…uvwxyz",
      "platform": "PUSH_PLATFORM_ANDROID",
      "outcome": "PUSH_OUTCOME_QUEUED",
      "attempts": 0,
      "nextAttemptAt": "2026-12-01T10:00:02Z",
      "createdAt": "2026-12-01T10:00:02Z"
    }
  ],
  "duplicate": false
}
```

One delivery per target. A send is queued, not delivered: a delivery starts
`PUSH_OUTCOME_QUEUED` and its outcome arrives later as a push webhook. The
token itself is never sent back, only `targetDisplay`.

| Code | On `SendPush` it means |
| --- | --- |
| `invalid_argument` | The request is wrong: no provider, no key, not exactly one kind of target, a bad token or topic, nothing to show, or a payload past FCM's 4 KB. |
| `not_found` | No such provider in the tenant. |
| `already_exists` | The idempotency key was used for a different request. |
| `failed_precondition` | The gateway cannot decrypt the provider's credentials. **Not** a suppressed recipient, as it is on the mail send. |
| `unauthenticated`, `permission_denied` | The key, or its scope. |

### Reading a push back

`GetPushMessage` (`{"id": "<messageId>"}`, scope **`push:read`**) answers with
`{"message": {…}}`: the message's `id`, `providerId`, `idempotencyKey`,
`recipientId`, `targetKind`, `payloadJson`, `metadata`, `createdAt` and its
`deliveries` as they stand now. An unknown id is `not_found`.

### What the SDKs add

`SendPush` / `sendPush` and `PushMessage` / `pushMessage`:

- A push with no idempotency key is refused before anything is sent, and so is
  a read with no id. The gateway would refuse the first; it would answer the
  second with `not_found` for the wrong reason.
- `already_exists` is the idempotency-key conflict error, as on the mail send.
  `failed_precondition` is left as the API error, because it means something
  else here.
- With transport retries turned on, a push whose outcome is unknown is asked
  again. Every push carries a key, so the repeat finds the first send.
- `targetKind` and `payloadJson` are not decoded: the deliveries say which
  target each is, and the payload is what the caller sent.

---

## Sending a WhatsApp message

WhatsApp goes through Qontak (Mekari's WhatsApp Business API), from a WhatsApp
provider configured on the gateway: one WhatsApp number, whose Qontak
credentials stay there. A business may only *start* a conversation with an
approved template, so a send names a template and fills in its placeholders;
free text is only a reply inside a customer's 24-hour window, and that is the
gateway console's inbox, not this procedure.

### The request

```
POST https://mail.example.com/panmail.v1.WhatsAppService/SendWhatsApp
Content-Type: application/json
X-API-Key: <your key>
```

The key needs **`whatsapp:send`**, which no key gets by default.

```json
{
  "providerId": "3f1c2b7a-…",
  "templateId": "0193b2f1-…",
  "language": "id",
  "idempotencyKey": "invoice-1042/ready",
  "recipients": [
    { "number": "6281234567890", "name": "Ana", "values": ["Ana", "INV-1042"] }
  ],
  "mode": "WHATS_APP_SEND_MODE_DIRECT",
  "name": "Invoice ready",
  "metadata": { "invoice": "1042" }
}
```

| Field | Notes |
| --- | --- |
| `providerId` | The WhatsApp number to send from. |
| `templateId`, `language` | An **approved** template of that number's, as the gateway stores it (the console lists them, synced from Qontak). Empty `language` takes the template's. |
| `idempotencyKey` | At most 200 bytes. The gateway makes one up when it is empty, and then a repeat is a second send; the SDKs require it. A repeat with the same key and the same request answers with the first send and `"duplicate": true`; the same key with a different request is `already_exists`. |
| `recipients` | At least one, no number twice. `number` in international form with no `+` (`6281…`); `values` fill the template body's `{{1}}`, `{{2}}`, … in order, exactly as many as the template has. |
| `mode` | `WHATS_APP_SEND_MODE_DIRECT` (the default) sends one Qontak call per number through the gateway's queue, retried on its own. `WHATS_APP_SEND_MODE_BULK` uploads the numbers as one Qontak contact list and sends one broadcast. |
| `name` | Yours, for finding the send later. A bulk send's broadcast carries it. |
| `headerFormat`, `headerParams`, `buttons` | Only for a template with a header (`IMAGE`, `VIDEO`, `DOCUMENT`, `TEXT`) or dynamic buttons: `headerParams` are `{key, value, filename}`, `buttons` are `{index, type, value}`. |
| `sendAt` | Schedules a **bulk** send, at most 30 days ahead (RFC 3339). On a direct send it is `invalid_argument`. |
| `metadata` | Yours: echoed back in every WhatsApp webhook for this send. |

### The response

```json
{
  "message": {
    "id": "0193b2f1-…",
    "providerId": "3f1c2b7a-…",
    "idempotencyKey": "invoice-1042/ready",
    "name": "Invoice ready",
    "mode": "WHATS_APP_SEND_MODE_DIRECT",
    "templateId": "0193b2f1-…",
    "templateName": "invoice_ready",
    "language": "id",
    "recipients": 1,
    "metadata": { "invoice": "1042" },
    "createdAt": "2026-12-01T10:00:02Z",
    "deliveries": [
      {
        "id": "0193b2f1-…",
        "messageId": "0193b2f1-…",
        "providerId": "3f1c2b7a-…",
        "toNumber": "6281234567890",
        "toName": "Ana",
        "outcome": "WHATS_APP_OUTCOME_QUEUED",
        "status": "WHATS_APP_STATUS_UNSPECIFIED",
        "attempts": 0,
        "nextAttemptAt": "2026-12-01T10:00:02Z",
        "createdAt": "2026-12-01T10:00:02Z"
      }
    ]
  },
  "duplicate": false
}
```

A send is queued, not delivered. There are two things to follow, and they are
different:

- **`outcome`** is whether Qontak took the send: `QUEUED`, `ACCEPTED`,
  `RETRYING` or `FAILED`. It arrives as `WHATSAPP_ACCEPTED` or
  `WHATSAPP_FAILED`.
- **`status`** is what WhatsApp did with it afterwards: `PENDING`, `SENT`,
  `DELIVERED`, `READ` or `FAILED`, arriving as `WHATSAPP_STATUS`. It stays
  `UNSPECIFIED` until WhatsApp says something.

A direct send has one delivery per number. A bulk send's deliveries fill in as
WhatsApp reports each number; until then the message's `bulkState`
(`WHATS_APP_BULK_STATE_UPLOADING`, `IMPORTING`, `SENT`, `FAILED`) and
`bulkError` say how the broadcast is going.

The send itself never calls Qontak: the gateway stores it and answers, and a
worker makes the calls. So nothing Qontak says is a refusal of `SendWhatsApp`;
it arrives as `WHATSAPP_FAILED` instead. Qontak's answer to a call that timed
out is unknown, and the gateway does not
guess: it retries only a call that provably never left, and marks the rest
`FAILED` with "outcome unknown" rather than risk sending a WhatsApp twice.

| Code | On `SendWhatsApp` it means |
| --- | --- |
| `invalid_argument` | The request is wrong: no recipients, a number given twice, the wrong count of `values` for the template, a value WhatsApp refuses (empty, multi-line), a template that is not approved, or `sendAt` on a direct send or more than 30 days ahead. |
| `not_found` | No such provider or template in the tenant, an empty id included. |
| `already_exists` | The idempotency key was used for a different request. |
| `unauthenticated`, `permission_denied` | The key, or its scope. |

### Reading a send back

`GetWhatsAppMessage` (`{"id": "<message id>"}`, scope **`whatsapp:read`**)
answers with `{"message": {…}}`, the same message as the send's response with
its `deliveries` as they stand now. An unknown id is `not_found`.

### What the SDKs add

`SendWhatsApp` / `sendWhatsApp` and `WhatsAppMessage` / `whatsAppMessage`:

- A send with no idempotency key, one over 200 bytes, no provider, no
  template, no recipients, a recipient with no number, an unknown mode, or a
  `sendAt` on a direct send is refused before anything is sent, and so is a
  read with no id.
- `already_exists` is the idempotency-key conflict error, as on the mail send.
  Any other refusal is left as the API error.
- With transport retries turned on, a send whose outcome is unknown is asked
  again. Every send carries a key, so the repeat finds the first send.
- `sendAt` is written as RFC 3339 in UTC, whatever zone the caller's time is in.

The rest of the WhatsApp service (providers, templates, the inbox and its
replies, reports) is the gateway console's and has no SDK method; its
procedures are in [`whatsapp.proto`](../proto/panmail/v1/whatsapp.proto).

---

## Sending a Telegram message

Telegram goes through the Telegram Bot API, from a bot set up in the gateway's
console with its @BotFather token (the token stays on the gateway, sealed). A
bot may write to a person who has pressed Start on it, to a group it is a
member of, and to a channel where it is an admin. There are no templates and no
reply window.

### The request

```
POST https://mail.example.com/panmail.v1.TelegramService/SendTelegram
Content-Type: application/json
X-API-Key: <your key>
```

The key needs **`telegram:send`**, which no key gets by default.

```json
{
  "botId": "3f1c2b7a-…",
  "idempotencyKey": "order-1042/shipped",
  "recipients": [
    { "chatId": "123456789", "name": "Ana" },
    { "chatId": "@acme_news" }
  ],
  "content": {
    "type": "TELEGRAM_MEDIA_TYPE_PHOTO",
    "text": "<b>Order A-1042</b> has shipped.",
    "parseMode": "TELEGRAM_PARSE_MODE_HTML",
    "mediaUrl": "https://cdn.example.com/parcel.jpg",
    "buttons": [
      { "buttons": [
        { "text": "Track", "url": "https://acme.example/t/1042" },
        { "text": "Help", "callbackData": "help:1042" }
      ] }
    ],
    "silent": true
  },
  "name": "Shipping notices",
  "metadata": { "order": "1042" }
}
```

| Field | Notes |
| --- | --- |
| `botId` | The bot to send from. |
| `idempotencyKey` | At most 200 bytes, not starting with `auto:` (the gateway's own). The gateway makes one up when it is empty, and then a repeat is a second send; the SDKs require it. A repeat with the same key and the same request answers with the first send and `"duplicate": true`; the same key with a different request is `already_exists`. |
| `recipients` | 1 to 10,000, no chat twice. `chatId` is a numeric chat id (negative for a group or channel) or a public channel's `@username`; `name` is yours. |
| `content.type` | `TEXT`, `PHOTO`, `DOCUMENT`, `VIDEO`, `AUDIO`, `VOICE` or `ANIMATION`, as `TELEGRAM_MEDIA_TYPE_…`. |
| `content.text` | The message (at most 4,096 characters), or a file's caption (1,024). Required on a text send. |
| `content.parseMode` | `TELEGRAM_PARSE_MODE_HTML` or `TELEGRAM_PARSE_MODE_MARKDOWN_V2`; absent is plain text. |
| `content.mediaUrl`, `content.mediaId` | A file send has exactly one: an https link Telegram fetches, or the id `UploadTelegramMedia` returned. A text send has neither. |
| `content.buttons` | Rows of inline buttons, each with `text` and exactly one of `url` and `callbackData` (at most 64 bytes, which comes back as a `TELEGRAM_MESSAGE_RECEIVED` of type `callback` when pressed). |
| `content.silent`, `protectContent`, `disableLinkPreview` | No sound; no forwarding or saving; no link preview, on a text send only. |
| `name`, `metadata` | Yours: `metadata` is echoed back in every Telegram webhook for this send. |

### Uploading a file

`UploadTelegramMedia` (scope **`telegram:send`**) takes
`{"botId", "fileName", "contentType", "content"}`, `content` base64 as protobuf
JSON spells bytes, at most 35 MB (10 MB for a photo), and answers
`{"mediaId", "size"}`, `size` an int64 string. The file is kept seven days and
goes to Telegram once, however many chats a send has.

### The response

```json
{
  "message": {
    "id": "0193b2f1-…",
    "botId": "3f1c2b7a-…",
    "idempotencyKey": "order-1042/shipped",
    "name": "Shipping notices",
    "content": { "type": "TELEGRAM_MEDIA_TYPE_PHOTO", "text": "…", "parseMode": "TELEGRAM_PARSE_MODE_HTML", "mediaUrl": "…" },
    "recipients": 2,
    "metadata": { "order": "1042" },
    "createdAt": "2026-12-01T10:00:02Z",
    "deliveries": [
      {
        "id": "0193b2f1-…",
        "messageId": "0193b2f1-…",
        "botId": "3f1c2b7a-…",
        "chatId": "123456789",
        "chatName": "Ana",
        "outcome": "TELEGRAM_OUTCOME_QUEUED",
        "nextAttemptAt": "2026-12-01T10:00:02Z",
        "createdAt": "2026-12-01T10:00:02Z"
      }
    ]
  },
  "duplicate": false
}
```

A send is queued, not delivered. Each delivery's `outcome` is `QUEUED`,
`SENT`, `RETRYING` or `FAILED`, arriving as `TELEGRAM_SENT` or
`TELEGRAM_FAILED`. `SENT` is the last good state: bots get no delivery or read
receipts. A failed delivery's `failure` says why: `BLOCKED`, `CHAT_NOT_FOUND`,
`NOT_A_MEMBER`, `DEACTIVATED`, `BAD_REQUEST`, `UNAUTHORIZED` (the bot's token;
the bot is paused), `UNKNOWN` (a call cut off midway, never resent in case it
went out) or `GAVE_UP`. `telegramMessageId` is an int64, so a string. The
response carries the first 100 deliveries.

The send itself never calls Telegram: the gateway stores it and a worker sends,
within the bot's rate limit, honouring Telegram's `retry_after`.

| Code | On `SendTelegram` it means |
| --- | --- |
| `invalid_argument` | The request is wrong: no chats, a chat twice, text too long, a file send with no file or with both, a bad button, an `auto:` key. |
| `not_found` | No such bot, or no such uploaded file for that bot. |
| `already_exists` | The idempotency key was used for a different request. |
| `unauthenticated`, `permission_denied` | The key, or its scope. |

### Reading a send back

`GetTelegramMessage` (`{"id": "<message id>"}`, scope **`telegram:read`**)
answers with `{"message": {…}}`, the same message as the send's response with
its `deliveries` as they stand now. An unknown id is `not_found`.

### What the SDKs add

`SendTelegram` / `sendTelegram`, `TelegramMessage` / `telegramMessage` and
`UploadTelegramMedia` / `uploadTelegramMedia`:

- A send with no idempotency key, one over 200 bytes or starting with `auto:`,
  no bot, no chats or more than 10,000, a chat with no id, an unknown type or
  parse mode, a text send with no text or with a file, a file send without
  exactly one of `mediaId` and `mediaUrl`, `disableLinkPreview` on a file, or a
  button without exactly one of a link and callback data is refused before
  anything is sent. So are a read with no id and an upload with no bot, name or
  content, or over 35 MB.
- `already_exists` is the idempotency-key conflict error. Any other refusal
  is left as the API error.
- With transport retries turned on, a send whose outcome is unknown is asked
  again; every send carries a key, so the repeat finds the first send. An
  upload is never retried: a repeat would store the file twice.

Bots, the inbox and its replies, file downloads and reports are the gateway
console's and have no SDK method; their procedures are in
[`telegram.proto`](../proto/panmail/v1/telegram.proto).

---

## Generating your own client

The protos are published in [`../proto`](../proto), copied verbatim from the
gateway: the import closures of `SendEmail`, `ListEmailProviders`,
`ListEvents`, `CheckSuppression` and `RemoveSuppression`, the push,
WhatsApp and Telegram services, and the webhook vocabulary. You do not need them to use an SDK or to POST JSON — they
are there for the case where you would rather generate a client than write one.
