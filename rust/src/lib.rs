//! A client for the [panmail](https://github.com/gsoultan/panmail) gateway,
//! on the [kinetio](https://github.com/gsoultan/kinetio) runtime.
//!
//! It speaks the gateway's wire contract (`docs/WIRE.md` in this
//! repository): the Connect protocol's JSON mode over HTTP/1.1, with the
//! API key in `X-API-Key`. That contract is the same on panmail v2 (Go)
//! and v3 (Rust), so one client talks to either.
//!
//! * [`Client::send`] queues a [`Message`], with the gateway's refusals
//!   typed by what a caller does about them ([`Error`]), rate limits waited
//!   out and unknown outcomes repeated only when asked, and only for a
//!   send with an idempotency key.
//! * [`Client::list_providers`], [`Client::check_suppression`],
//!   [`Client::remove_suppression`] and [`Client::ready`].
//! * [`WebhookVerifier`] checks a delivery's signature and timestamp, with
//!   no runtime needed.
//!
//! Once a client's connections are warm, a send allocates nothing: the
//! request is written into a buffer the connection keeps, and the answer
//! is read in place. Verifying a webhook allocates nothing at all.
//!
//! A [`Client`] belongs to the core that made it (thread-per-core): make
//! one per core and keep it.
//!
//! Without the default `client` feature the crate is the message checks
//! and webhook verification alone, with no dependency.

#![forbid(unsafe_code)]
// Without the client, the request side of the wire codec has no caller.
#![cfg_attr(not(feature = "client"), allow(dead_code))]
#![deny(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    clippy::indexing_slicing,
    clippy::unreachable,
    clippy::todo,
    clippy::unimplemented
)]

mod base64;
#[cfg(feature = "client")]
mod client;
mod error;
mod json;
mod message;
mod sha256;
mod types;
pub mod webhook;

#[cfg(feature = "client")]
pub use client::{
    Client, ClientBuilder, Provider, ProviderFilter, SendResult, SuppressionCheck, TlsConfig,
    DEFAULT_TIMEOUT,
};
pub use error::{ApiError, Code, Error, Transport};
pub use message::{Attachment, Message};
pub use types::{ProviderType, Status, TriggerEvent};
pub use webhook::{WebhookError, WebhookEvent, WebhookHeaders, WebhookVerifier};

#[doc(hidden)]
pub mod __fuzz {
    //! The parsers, for `tests/fuzz.rs`. Not part of the API.

    /// Run every reader in the crate over `input`; the result is ignored,
    /// only a panic matters.
    pub fn all(input: &[u8]) {
        let _ = crate::json::validate(input);
        let _ = crate::json::object(input, |_, _| Ok(()));
        let _ = crate::json::array(input, |_| Ok(()));
        let _ = crate::error::decode(input, 500);
        #[cfg(feature = "client")]
        {
            let _ = crate::client::decode_send(input);
            let mut out = Vec::new();
            let _ = crate::client::decode_providers(input, None, &mut out);
        }
        if let Ok(text) = std::str::from_utf8(input) {
            let message = crate::Message {
                provider_id: "p",
                from: text,
                to: &[text],
                text,
                template_data: text,
                in_reply_to: text,
                idempotency_key: text,
                ..crate::Message::default()
            };
            if message.validate().is_ok() {
                let mut out = Vec::new();
                message.encode(&mut out);
                assert!(crate::json::validate(&out).is_ok(), "encoded invalid JSON");
            }
            let verifier = crate::WebhookVerifier::new("s");
            let headers = crate::WebhookHeaders {
                signature: Some(text),
                timestamp: Some(text),
                event: Some(text),
                delivery: Some(text),
            };
            let _ = verifier.verify_at(&headers, input, 0);
        }
    }
}
