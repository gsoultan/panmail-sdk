# panmail (Rust)

A Rust client for sending mail through a [panmail](https://github.com/gsoultan/panmail)
gateway, on the [kinetio](https://github.com/gsoultan/kinetio) runtime. No Tokio.

It speaks the gateway's [wire contract](../docs/WIRE.md): Connect JSON over
HTTP/1.1 with the key in `X-API-Key`. Panmail v2 (Go) and v3 (Rust) serve the
same contract, so one client talks to either.

```toml
[dependencies]
panmail = { git = "https://github.com/gsoultan/panmail-sdk" }
kinetio = "0.3.6"
```

```rust
use panmail::{Client, Error, Message};

#[kinetio::main]
async fn main() -> Result<(), Error> {
    // One per core, kept: it holds the connections and their buffers.
    let client = Client::builder("https://mail.example.com", &std::env::var("PANMAIL_API_KEY").unwrap_or_default())
        .build()?;

    let result = client
        .send(&Message {
            provider_id: "0f8b...",
            from: "noreply@example.com",
            to: &["someone@example.org"],
            subject: "Your receipt",
            html: "<p>Thanks for your order.</p>",
            text: "Thanks for your order.",
            idempotency_key: "order-1042/receipt",
            ..Message::default()
        })
        .await;

    match result {
        Ok(sent) => println!("queued {}", sent.message_id()),
        Err(Error::RateLimited { retry_after, .. }) => {
            // Safe to repeat after `retry_after`.
            let _ = retry_after;
        }
        Err(other) => return Err(other),
    }
    Ok(())
}
```

## What it does

| Call | Procedure | Key scope |
| --- | --- | --- |
| `send` | `EmailService/SendEmail` | `email:send` |
| `list_providers` | `EmailProviderService/ListEmailProviders` | `providers:read` |
| `check_suppression`, `remove_suppression` | `SuppressionService/…` | the suppression scopes |
| `ready` | `POST /readyz` | none |
| `WebhookVerifier::verify` | (receiving) | the subscription's secret |

Everything else the Go and PHP clients do (events, push, WhatsApp, Telegram,
typed webhook payloads) is not in the Rust client yet.

The behaviour is the Go client's, rule for rule: the refusals are typed by
what a caller does about them (`Error::RateLimited`, `BacklogFull`,
`SuppressedRecipient`, `IdempotencyKeyConflict`, `Auth`, `Api`); a rate limit
is waited out only with `rate_limit_retries(n)`; a send whose outcome is
unknown is repeated only with `transport_retries(n)` *and* an idempotency key;
redirects are refused so the key never goes to another host; `http://` is
refused except to a loopback host; responses are bounded at 1 MiB; a listing
checks the provider type again and refuses a page token handed out twice.

Two differences, both from the runtime:

- **Deadlines.** Go takes a `context`; here `timeout(d)` bounds each request,
  connecting included (default 30 s), and wrapping a call in
  `kinetio::time::timeout` bounds the whole of it. A call dropped part way
  closes its connection rather than leaving it half read.
- **Ownership.** A `Client` is `!Send`: it belongs to the core that made it,
  as everything on a thread-per-core runtime does. Make one per core.

## Performance

- **Zero allocation once warm.** Each connection keeps its request and
  response buffers (`kinetio_http::client::ClientConn`); the message is
  borrowed, encoded straight into the request buffer, and the answer is read
  in place. The message id comes back inline, not as a `String`.
  `tests/alloc.rs` counts: 2,000 warm sends and suppression checks, with an
  attachment, template data and an idempotency key, allocate nothing.
  Verifying a webhook allocates nothing either.
- **One write and one read per send** on a kept-alive connection.
- **No dependency of its own.** JSON, base64, SHA-256 and HMAC are written
  here; the rest is kinetio-http and the TLS it already uses (rustls).
  Without the default `client` feature the crate has no dependency at all:
  message checks and webhook verification only.

## Safety

`#![forbid(unsafe_code)]`, and the library denies `unwrap`, `expect`,
`panic!`, `unreachable!` and unchecked indexing. Every length the gateway
sends is bounded before it is used, JSON is read no deeper than 64 levels,
and `tests/fuzz.rs` feeds 220,000 broken bodies through every reader and 300
broken HTTP answers through the client: each comes back as an error.

## Webhooks

```rust
let verifier = panmail::WebhookVerifier::new(&secret); // once
let headers = panmail::WebhookHeaders::from_fn(|name| request.header(name));
let event = verifier.verify(&headers, raw_body)?;
// event.event, event.delivery_id (deduplicate on it), event.data (raw JSON)
```

It compares in constant time, checks the timestamp is within five minutes
either way, verifies the bytes as they arrived, and refuses a delivery with
no signature. Checked against `testdata/webhook-signatures.json`, the vectors
every client in this repository shares.

## Development

```bash
cd rust
cargo test
cargo test --no-default-features
cargo clippy --all-targets -- -D warnings
```
