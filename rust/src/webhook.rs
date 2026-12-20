//! Verifying the gateway's webhook deliveries.
//!
//! ```text
//! signature = "sha256=" + hex(HMAC_SHA256(secret, timestamp + "." + raw_body))
//! ```
//!
//! A verifier compares in constant time, checks the timestamp is recent in
//! both directions, uses the bytes as they arrived, and refuses a delivery
//! with no signature. [`WebhookVerifier`] does all four, needs no runtime,
//! and allocates nothing.

use std::borrow::Cow;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use crate::json::{self, Value};
use crate::sha256::{HmacKey, LEN};
use crate::TriggerEvent;

/// The header carrying `sha256=<hex>`.
pub const SIGNATURE_HEADER: &str = "X-Panmail-Signature";
/// The header carrying the Unix seconds that were signed.
pub const TIMESTAMP_HEADER: &str = "X-Panmail-Timestamp";
/// The header carrying the [`TriggerEvent`] name.
pub const EVENT_HEADER: &str = "X-Panmail-Event";
/// The header carrying the delivery id, stable across retries of the same
/// notification: what a receiver deduplicates on.
pub const DELIVERY_HEADER: &str = "X-Panmail-Delivery";

/// How far a delivery's timestamp may be from now, either way, by default.
pub const DEFAULT_TOLERANCE: Duration = Duration::from_secs(5 * 60);

const PREFIX: &[u8] = b"sha256=";
const SIGNATURE_LEN: usize = PREFIX.len() + 2 * LEN;

/// Why a delivery was refused.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
#[non_exhaustive]
pub enum WebhookError {
    /// No signature or no timestamp. A subscription with no secret is
    /// delivered unsigned rather than not delivered, so this is a real
    /// request reaching a real endpoint; set a secret on it.
    Unsigned,
    /// The verifier has no secret.
    NoSecret,
    /// The timestamp is not a number.
    BadTimestamp,
    /// The timestamp is further from now than the tolerance allows.
    Stale,
    /// The signature does not match the body.
    BadSignature,
    /// The body is signed but is not a webhook envelope.
    NotAnEnvelope,
}

impl std::fmt::Display for WebhookError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(match self {
            WebhookError::Unsigned => "panmail: the webhook carried no signature",
            WebhookError::NoSecret => {
                "panmail: the webhook could not be verified: no signing secret was supplied"
            }
            WebhookError::BadTimestamp => {
                "panmail: the webhook could not be verified: the timestamp is not a number"
            }
            WebhookError::Stale => {
                "panmail: the webhook could not be verified: the timestamp is outside the tolerance"
            }
            WebhookError::BadSignature => {
                "panmail: the webhook could not be verified: the signature does not match the body"
            }
            WebhookError::NotAnEnvelope => {
                "panmail: the webhook could not be verified: the body is signed but not a webhook envelope"
            }
        })
    }
}

impl std::error::Error for WebhookError {}

/// The headers a verifier reads, taken from whatever your HTTP server
/// gives you. [`WebhookHeaders::from_fn`] fills them from a lookup.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct WebhookHeaders<'a> {
    /// `X-Panmail-Signature`.
    pub signature: Option<&'a str>,
    /// `X-Panmail-Timestamp`.
    pub timestamp: Option<&'a str>,
    /// `X-Panmail-Event`.
    pub event: Option<&'a str>,
    /// `X-Panmail-Delivery`.
    pub delivery: Option<&'a str>,
}

impl<'a> WebhookHeaders<'a> {
    /// Fill the headers by calling `get` with each name (as the constants
    /// in this module spell them; header names are case-insensitive).
    pub fn from_fn(mut get: impl FnMut(&str) -> Option<&'a str>) -> WebhookHeaders<'a> {
        WebhookHeaders {
            signature: get(SIGNATURE_HEADER),
            timestamp: get(TIMESTAMP_HEADER),
            event: get(EVENT_HEADER),
            delivery: get(DELIVERY_HEADER),
        }
    }
}

/// A verified delivery. Everything borrows from the body and headers.
#[derive(Clone, Debug, PartialEq, Eq)]
#[non_exhaustive]
pub struct WebhookEvent<'a> {
    /// What it is about.
    pub event: TriggerEvent,
    /// The event's name as sent: the envelope's `event`, or the header's
    /// when the envelope has none. Kept for names this crate does not know.
    pub event_name: Cow<'a, str>,
    /// The tenant it belongs to.
    pub tenant_id: Cow<'a, str>,
    /// The signed Unix seconds.
    pub timestamp: i64,
    /// `X-Panmail-Delivery`: deduplicate on this.
    pub delivery_id: &'a str,
    /// The envelope's `data`, as raw JSON bytes (`b"null"` when absent).
    pub data: &'a [u8],
}

/// Verifies deliveries signed with one secret. Make it once and keep it:
/// the key's HMAC pads are hashed when it is made, so each verification
/// costs only the body. It can be shared between threads.
#[derive(Clone)]
pub struct WebhookVerifier {
    key: Option<HmacKey>,
    tolerance: Duration,
}

impl std::fmt::Debug for WebhookVerifier {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("WebhookVerifier")
            .field("tolerance", &self.tolerance)
            .finish_non_exhaustive()
    }
}

impl WebhookVerifier {
    /// A verifier for `secret`, with the default tolerance. An empty secret
    /// makes a verifier that refuses everything with
    /// [`WebhookError::NoSecret`].
    #[must_use]
    pub fn new(secret: &str) -> WebhookVerifier {
        WebhookVerifier {
            key: (!secret.is_empty()).then(|| HmacKey::new(secret.as_bytes())),
            tolerance: DEFAULT_TOLERANCE,
        }
    }

    /// How far a timestamp may be from now, either way. Zero keeps the
    /// default; wider is weaker.
    #[must_use]
    pub fn tolerance(mut self, tolerance: Duration) -> WebhookVerifier {
        if !tolerance.is_zero() {
            self.tolerance = tolerance;
        }
        self
    }

    /// Verify a delivery against the clock.
    ///
    /// `body` must be the bytes as they arrived: the signature covers them
    /// down to key order and whitespace.
    ///
    /// # Errors
    /// [`WebhookError`], saying why it was refused.
    pub fn verify<'a>(
        &self,
        headers: &WebhookHeaders<'a>,
        body: &'a [u8],
    ) -> Result<WebhookEvent<'a>, WebhookError> {
        let now = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map_or(0, |d| i64::try_from(d.as_secs()).unwrap_or(i64::MAX));
        self.verify_at(headers, body, now)
    }

    /// [`WebhookVerifier::verify`] with `now` given in Unix seconds.
    ///
    /// # Errors
    /// [`WebhookError`], saying why it was refused.
    pub fn verify_at<'a>(
        &self,
        headers: &WebhookHeaders<'a>,
        body: &'a [u8],
        now: i64,
    ) -> Result<WebhookEvent<'a>, WebhookError> {
        let key = self.key.as_ref().ok_or(WebhookError::NoSecret)?;
        let (Some(signature), Some(raw_timestamp)) = (headers.signature, headers.timestamp) else {
            return Err(WebhookError::Unsigned);
        };
        if signature.is_empty() || raw_timestamp.is_empty() {
            return Err(WebhookError::Unsigned);
        }
        let timestamp: i64 = raw_timestamp
            .trim()
            .parse()
            .map_err(|_| WebhookError::BadTimestamp)?;
        let tolerance = i64::try_from(self.tolerance.as_secs()).unwrap_or(i64::MAX);
        if now.abs_diff(timestamp) > tolerance.unsigned_abs() {
            return Err(WebhookError::Stale);
        }
        if !constant_time_eq(&sign(key, timestamp, body), signature.as_bytes()) {
            return Err(WebhookError::BadSignature);
        }

        let mut event = None;
        let mut tenant = None;
        let mut data: &[u8] = b"null";
        json::object(body, |name, value| {
            match value {
                Value::Str(s) if name.is("event") => event = Some(s),
                Value::Str(s) if name.is("tenant_id") => tenant = Some(s),
                Value::Object(raw) | Value::Array(raw) if name.is("data") => data = raw,
                _ => {}
            }
            Ok(())
        })
        .map_err(|_| WebhookError::NotAnEnvelope)?;
        let event_name = match event {
            Some(name) if name.len() > 0 => name.text(),
            _ => Cow::Borrowed(headers.event.unwrap_or("")),
        };
        Ok(WebhookEvent {
            event: TriggerEvent::from_name(&event_name),
            event_name,
            tenant_id: tenant.map_or(Cow::Borrowed(""), json::Str::text),
            timestamp,
            delivery_id: headers.delivery.unwrap_or(""),
            data,
        })
    }
}

/// `sha256=<hex>` for `timestamp` and `body`.
pub(crate) fn sign(key: &HmacKey, timestamp: i64, body: &[u8]) -> [u8; SIGNATURE_LEN] {
    // The timestamp and its dot, in a fixed buffer: at most 20 digits and
    // a sign, so this stays off the heap.
    let mut scratch = [0u8; 24];
    let mut len = 0;
    let mut n = timestamp.unsigned_abs();
    let mut digits = [0u8; 20];
    let mut at = digits.len();
    loop {
        at -= 1;
        if let Some(slot) = digits.get_mut(at) {
            *slot = b'0' + (n % 10) as u8;
        }
        n /= 10;
        if n == 0 || at == 0 {
            break;
        }
    }
    let sign_byte: &[u8] = if timestamp < 0 { b"-" } else { b"" };
    for &b in sign_byte
        .iter()
        .chain(digits.get(at..).unwrap_or(&[]))
        .chain(b".")
    {
        if let Some(slot) = scratch.get_mut(len) {
            *slot = b;
            len += 1;
        }
    }
    let mut mac = key.start();
    mac.update(scratch.get(..len).unwrap_or(&[]));
    mac.update(body);
    let sum = key.finish(mac);
    let mut out = [0u8; SIGNATURE_LEN];
    if let Some(prefix) = out.get_mut(..PREFIX.len()) {
        prefix.copy_from_slice(PREFIX);
    }
    const HEX: &[u8; 16] = b"0123456789abcdef";
    for (pair, byte) in out
        .get_mut(PREFIX.len()..)
        .unwrap_or(&mut [])
        .chunks_exact_mut(2)
        .zip(sum)
    {
        if let [hi, lo] = pair {
            *hi = HEX.get(usize::from(byte >> 4)).copied().unwrap_or(b'0');
            *lo = HEX.get(usize::from(byte & 0xf)).copied().unwrap_or(b'0');
        }
    }
    out
}

/// Compare without returning early, so the time taken says nothing about
/// how much of a guess was right.
fn constant_time_eq(want: &[u8], got: &[u8]) -> bool {
    if want.len() != got.len() {
        return false;
    }
    let diff = want.iter().zip(got).fold(0u8, |acc, (a, b)| acc | (a ^ b));
    diff == 0
}

#[cfg(test)]
mod tests {
    #![allow(clippy::unwrap_used, clippy::panic, clippy::indexing_slicing)]

    use super::*;

    struct Vector {
        name: String,
        secret: String,
        timestamp: i64,
        body: String,
        signature: String,
    }

    fn vectors() -> Vec<Vector> {
        let mut out = Vec::new();
        json::object(
            include_bytes!("../../testdata/webhook-signatures.json"),
            |key, value| {
                let Value::Array(items) = value else {
                    return Ok(());
                };
                if !key.is("vectors") {
                    return Ok(());
                }
                json::array(items, |item| {
                    let Value::Object(item) = item else { panic!() };
                    let mut v = Vector {
                        name: String::new(),
                        secret: String::new(),
                        timestamp: 0,
                        body: String::new(),
                        signature: String::new(),
                    };
                    json::object(item, |k, val| {
                        match val {
                            Value::Str(s) if k.is("name") => v.name = s.text().into_owned(),
                            Value::Str(s) if k.is("secret") => v.secret = s.text().into_owned(),
                            Value::Str(s) if k.is("body") => v.body = s.text().into_owned(),
                            Value::Str(s) if k.is("signature") => {
                                v.signature = s.text().into_owned();
                            }
                            Value::Num(n) if k.is("timestamp") => {
                                v.timestamp = n.as_i64().unwrap();
                            }
                            _ => {}
                        }
                        Ok(())
                    })?;
                    out.push(v);
                    Ok(())
                })
            },
        )
        .unwrap();
        assert!(out.len() >= 9);
        out
    }

    #[test]
    fn signatures_match_the_shared_vectors() {
        for v in vectors() {
            let key = HmacKey::new(v.secret.as_bytes());
            let got = sign(&key, v.timestamp, v.body.as_bytes());
            assert_eq!(
                std::str::from_utf8(&got).unwrap(),
                v.signature,
                "{}",
                v.name
            );
        }
    }

    const BODY: &str = r#"{"event":"WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED","tenant_id":"t-1","timestamp":1700000000,"data":{"type":6,"recipient":"gone@example.org"}}"#;

    fn signed(secret: &str, timestamp: i64, body: &str) -> String {
        let got = sign(&HmacKey::new(secret.as_bytes()), timestamp, body.as_bytes());
        String::from_utf8(got.to_vec()).unwrap()
    }

    #[test]
    fn verifies_and_reads_the_envelope() {
        let signature = signed("whsec", 1_700_000_000, BODY);
        let headers = WebhookHeaders {
            signature: Some(&signature),
            timestamp: Some("1700000000"),
            event: Some("ignored when the envelope says"),
            delivery: Some("d-1"),
        };
        let v = WebhookVerifier::new("whsec");
        let event = v
            .verify_at(&headers, BODY.as_bytes(), 1_700_000_100)
            .unwrap();
        assert_eq!(event.event, TriggerEvent::MailBounced);
        assert_eq!(event.event_name, "WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED");
        assert!(matches!(event.event_name, Cow::Borrowed(_)));
        assert_eq!(event.tenant_id, "t-1");
        assert_eq!(event.timestamp, 1_700_000_000);
        assert_eq!(event.delivery_id, "d-1");
        assert_eq!(event.data, br#"{"type":6,"recipient":"gone@example.org"}"#);
    }

    #[test]
    fn the_event_header_is_used_when_the_envelope_has_none() {
        let body = r#"{"data":null}"#;
        let signature = signed("s", 10, body);
        let headers = WebhookHeaders {
            signature: Some(&signature),
            timestamp: Some("10"),
            event: Some("WEBHOOK_TRIGGER_EVENT_MAIL_HELD"),
            delivery: None,
        };
        let event = WebhookVerifier::new("s")
            .verify_at(&headers, body.as_bytes(), 10)
            .unwrap();
        assert_eq!(event.event, TriggerEvent::MailHeld);
        assert_eq!(event.data, b"null");
        assert_eq!(event.delivery_id, "");
    }

    #[test]
    fn refusals() {
        let v = WebhookVerifier::new("whsec");
        let good = signed("whsec", 1000, BODY);
        let at = |signature: Option<&str>, timestamp: Option<&str>, body: &str, now: i64| {
            let headers = WebhookHeaders {
                signature,
                timestamp,
                ..WebhookHeaders::default()
            };
            v.verify_at(&headers, body.as_bytes(), now).map(|_| ())
        };
        assert_eq!(
            at(None, Some("1000"), BODY, 1000),
            Err(WebhookError::Unsigned)
        );
        assert_eq!(
            at(Some(&good), None, BODY, 1000),
            Err(WebhookError::Unsigned)
        );
        assert_eq!(
            at(Some(""), Some("1000"), BODY, 1000),
            Err(WebhookError::Unsigned)
        );
        assert_eq!(
            at(Some(&good), Some("soon"), BODY, 1000),
            Err(WebhookError::BadTimestamp)
        );
        // Both directions.
        assert_eq!(
            at(Some(&good), Some("1000"), BODY, 1301),
            Err(WebhookError::Stale)
        );
        assert_eq!(
            at(Some(&good), Some("1000"), BODY, 699),
            Err(WebhookError::Stale)
        );
        assert_eq!(at(Some(&good), Some("1000"), BODY, 1300), Ok(()));
        // A moved timestamp, a changed byte, the wrong secret.
        assert_eq!(
            at(Some(&good), Some("1001"), BODY, 1000),
            Err(WebhookError::BadSignature)
        );
        let changed = BODY.replace("gone", "Gone");
        assert_eq!(
            at(Some(&good), Some("1000"), &changed, 1000),
            Err(WebhookError::BadSignature)
        );
        let other = signed("other", 1000, BODY);
        assert_eq!(
            at(Some(&other), Some("1000"), BODY, 1000),
            Err(WebhookError::BadSignature)
        );
        assert_eq!(
            at(Some(&good.to_uppercase()), Some("1000"), BODY, 1000),
            Err(WebhookError::BadSignature)
        );
        assert_eq!(
            at(Some(&good[..good.len() - 1]), Some("1000"), BODY, 1000),
            Err(WebhookError::BadSignature)
        );
        // Signed, but not an envelope.
        let text = signed("whsec", 1000, "not json");
        assert_eq!(
            at(Some(&text), Some("1000"), "not json", 1000),
            Err(WebhookError::NotAnEnvelope)
        );
        let none = WebhookVerifier::new("");
        let headers = WebhookHeaders {
            signature: Some(&good),
            timestamp: Some("1000"),
            ..WebhookHeaders::default()
        };
        assert_eq!(
            none.verify_at(&headers, BODY.as_bytes(), 1000).map(|_| ()),
            Err(WebhookError::NoSecret)
        );
        // Against the clock: a timestamp from 2023 is long stale.
        assert_eq!(
            v.verify(&headers, BODY.as_bytes()).map(|_| ()),
            Err(WebhookError::Stale)
        );
    }

    #[test]
    fn headers_from_a_lookup() {
        let headers = WebhookHeaders::from_fn(|name| match name {
            SIGNATURE_HEADER => Some("sig"),
            DELIVERY_HEADER => Some("d"),
            _ => None,
        });
        assert_eq!(headers.signature, Some("sig"));
        assert_eq!(headers.delivery, Some("d"));
        assert_eq!(headers.timestamp, None);
    }
}
