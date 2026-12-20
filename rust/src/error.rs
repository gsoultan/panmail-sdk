//! What can go wrong, sorted by what a caller does about it.
//!
//! The split worth keeping in mind is not which code the gateway sent but
//! which kind of answer it is. A *refusal* is a decision: the same request
//! is answered the same way until somebody changes something, so repeating
//! it spends attempts on an answer that cannot move. An *unknown outcome*
//! is a request that did not complete: the client does not know whether
//! the gateway acted on it, and repeating a send then may deliver it twice
//! unless it carries an idempotency key.

use std::fmt;
use std::time::Duration;

/// A Connect error code, as the gateway sends it in the error body.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
#[non_exhaustive]
#[allow(missing_docs)] // The names are the protocol's.
pub enum Code {
    Canceled,
    Unknown,
    InvalidArgument,
    DeadlineExceeded,
    NotFound,
    AlreadyExists,
    PermissionDenied,
    ResourceExhausted,
    FailedPrecondition,
    Aborted,
    OutOfRange,
    Unimplemented,
    Internal,
    Unavailable,
    DataLoss,
    Unauthenticated,
    /// No code in the body, or one this crate does not know.
    None,
}

impl Code {
    /// The code as Connect spells it, `""` for [`Code::None`].
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Code::Canceled => "canceled",
            Code::Unknown => "unknown",
            Code::InvalidArgument => "invalid_argument",
            Code::DeadlineExceeded => "deadline_exceeded",
            Code::NotFound => "not_found",
            Code::AlreadyExists => "already_exists",
            Code::PermissionDenied => "permission_denied",
            Code::ResourceExhausted => "resource_exhausted",
            Code::FailedPrecondition => "failed_precondition",
            Code::Aborted => "aborted",
            Code::OutOfRange => "out_of_range",
            Code::Unimplemented => "unimplemented",
            Code::Internal => "internal",
            Code::Unavailable => "unavailable",
            Code::DataLoss => "data_loss",
            Code::Unauthenticated => "unauthenticated",
            Code::None => "",
        }
    }

    pub(crate) fn from_name(name: &str) -> Code {
        const ALL: [Code; 16] = [
            Code::Canceled,
            Code::Unknown,
            Code::InvalidArgument,
            Code::DeadlineExceeded,
            Code::NotFound,
            Code::AlreadyExists,
            Code::PermissionDenied,
            Code::ResourceExhausted,
            Code::FailedPrecondition,
            Code::Aborted,
            Code::OutOfRange,
            Code::Unimplemented,
            Code::Internal,
            Code::Unavailable,
            Code::DataLoss,
            Code::Unauthenticated,
        ];
        ALL.into_iter()
            .find(|code| code.as_str() == name)
            .unwrap_or(Code::None)
    }
}

impl fmt::Display for Code {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// A refusal, as the gateway answered it: its Connect code, its message,
/// and the HTTP status it arrived with.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ApiError {
    /// The code in the body, as sent ([`Code::None`] when there was none).
    pub code: Code,
    /// The gateway's message, or the start of whatever else the body was;
    /// at most 4 KiB.
    pub message: String,
    /// The HTTP status.
    pub status: u16,
}

impl ApiError {
    /// The code, or the one the HTTP status implies when the body had
    /// none: what a proxy's own error page looks like.
    #[must_use]
    pub fn effective_code(&self) -> Code {
        if self.code != Code::None {
            return self.code;
        }
        match self.status {
            429 => Code::ResourceExhausted,
            401 => Code::Unauthenticated,
            403 => Code::PermissionDenied,
            _ => Code::None,
        }
    }
}

impl fmt::Display for ApiError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.message.is_empty() {
            write!(
                f,
                "the gateway refused the request: {} (http {})",
                self.code, self.status
            )
        } else if self.code == Code::None {
            write!(f, "http {}: {}", self.status, self.message)
        } else {
            write!(f, "{}: {}", self.code, self.message)
        }
    }
}

impl std::error::Error for ApiError {}

/// Why the request did not complete.
#[derive(Debug)]
#[non_exhaustive]
pub enum Transport {
    /// The connection could not be made, or failed under way.
    Io(std::io::Error),
    /// The name of the gateway's host did not resolve.
    Resolve(std::io::Error),
    /// The TLS handshake failed: most often a certificate that is not
    /// trusted or does not name the host.
    Tls(std::io::Error),
    /// The request took longer than the client's timeout.
    TimedOut,
    /// The answer was not HTTP/1.1, or was larger than 1 MiB.
    InvalidResponse,
}

impl fmt::Display for Transport {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Transport::Io(error) => write!(f, "connection failed: {error}"),
            Transport::Resolve(error) => write!(f, "could not resolve the gateway: {error}"),
            Transport::Tls(error) => write!(f, "TLS failed: {error}"),
            Transport::TimedOut => f.write_str("timed out"),
            Transport::InvalidResponse => f.write_str("the answer was not a usable HTTP response"),
        }
    }
}

/// Everything a call can return instead of its result.
#[derive(Debug)]
#[non_exhaustive]
pub enum Error {
    /// Refused here, before anything was sent: a field missing, out of
    /// range or contradicting another. Nothing reached the gateway, so the
    /// same call is refused again until it changes. A caller keeping a
    /// duplicate guard while an outcome is unknown can release it on this.
    InvalidMessage(String),
    /// A send over the tenant's or the provider's rate. Not accepted, so
    /// sending again after `retry_after` is safe. `None` when the gateway
    /// sent a `Retry-After` this client could not read.
    RateLimited {
        /// How long until the rate would allow the send.
        retry_after: Option<Duration>,
        /// The refusal.
        error: ApiError,
    },
    /// The tenant has more queued than its send rate can drain soon. Not
    /// accepted, and with no delay to quote: a queue clearing cannot be
    /// scheduled against. Slow down, or stop.
    BacklogFull(ApiError),
    /// A recipient is on the tenant's suppression list. The whole message
    /// was refused, not just that recipient's copy. The address and the
    /// reason are in the message.
    SuppressedRecipient(ApiError),
    /// The idempotency key was accepted within the last 24 hours for a
    /// different request. Nothing was sent: two different messages were
    /// given the same key.
    IdempotencyKeyConflict(ApiError),
    /// The API key was missing, rejected, or lacks the scope the call
    /// needs (`email:send`, `providers:read`, `suppressions:read`, ...);
    /// the gateway names the scope in the message.
    Auth(ApiError),
    /// The gateway answered its readiness check, and is not ready.
    NotReady {
        /// The state it reported (`"starting"`, `"degraded"`, ...).
        state: String,
        /// The checks that failed.
        failed: Vec<String>,
    },
    /// Any other refusal. `unknown` is a failure (storage, a provider
    /// connection) and is the one worth a backoff; the rest want the
    /// request changed.
    Api(ApiError),
    /// The request did not complete, so whether the gateway acted on it is
    /// not known. A send is repeated on this only with an idempotency key
    /// and [`ClientBuilder::transport_retries`](crate::ClientBuilder::transport_retries).
    UnknownOutcome(Transport),
    /// The gateway (or something in front of it) answered with a redirect,
    /// which is refused: following it would hand the API key to whatever
    /// host it named.
    Redirected {
        /// The status.
        status: u16,
    },
    /// The gateway answered 200 with a body this client cannot read.
    InvalidResponse(&'static str),
    /// The client could not be built: a bad base URL, key or header.
    Config(String),
}

impl Error {
    /// The refusal underneath, if this is one.
    #[must_use]
    pub fn api(&self) -> Option<&ApiError> {
        match self {
            Error::RateLimited { error, .. }
            | Error::BacklogFull(error)
            | Error::SuppressedRecipient(error)
            | Error::IdempotencyKeyConflict(error)
            | Error::Auth(error)
            | Error::Api(error) => Some(error),
            _ => None,
        }
    }

    /// Whether the gateway may have acted on the request: it did not
    /// complete, or a keyed send raced another with the same key
    /// (`aborted`). Every other refusal is a known outcome.
    #[must_use]
    pub fn is_unknown_outcome(&self) -> bool {
        match self {
            Error::UnknownOutcome(_) => true,
            Error::Api(error) => error.code == Code::Aborted,
            _ => false,
        }
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::InvalidMessage(why) => write!(f, "panmail: {why}"),
            Error::RateLimited {
                retry_after: Some(wait),
                error,
            } => write!(
                f,
                "panmail: send rate exceeded, retry after {}s: {error}",
                wait.as_secs()
            ),
            Error::RateLimited { error, .. } => {
                write!(f, "panmail: send rate exceeded: {error}")
            }
            Error::BacklogFull(error) => write!(
                f,
                "panmail: the tenant's queue is too deep to accept more: {error}"
            ),
            Error::SuppressedRecipient(error) => write!(
                f,
                "panmail: a recipient is suppressed, so the whole message was refused: {error}"
            ),
            Error::IdempotencyKeyConflict(error) => write!(
                f,
                "panmail: the idempotency key was already used for a different message: {error}"
            ),
            Error::Auth(error) => write!(f, "panmail: the api key was not accepted: {error}"),
            Error::NotReady { state, failed } if failed.is_empty() => {
                write!(f, "panmail: the gateway is not ready: {state:?}")
            }
            Error::NotReady { state, failed } => write!(
                f,
                "panmail: the gateway is not ready: {state:?}, failing {failed:?}"
            ),
            Error::Api(error) => write!(f, "panmail: {error}"),
            Error::UnknownOutcome(why) => write!(f, "panmail: the request did not complete: {why}"),
            Error::Redirected { status } => write!(
                f,
                "panmail: the gateway redirected (http {status}); refusing to forward the api key"
            ),
            Error::InvalidResponse(why) => {
                write!(f, "panmail: the gateway's response was not usable: {why}")
            }
            Error::Config(why) => write!(f, "panmail: {why}"),
        }
    }
}

impl std::error::Error for Error {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Error::UnknownOutcome(
                Transport::Io(error) | Transport::Resolve(error) | Transport::Tls(error),
            ) => Some(error),
            other => other.api().map(|e| e as _),
        }
    }
}

/// Which procedure a refusal answered: the same code means different
/// things on different procedures (`failed_precondition` is a suppressed
/// recipient only on a send), so classification travels with the call.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum Call {
    Send,
    Other,
}

/// Turn a refusal into what a caller acts on. `retry_after` is the
/// `Retry-After` header: `None` absent, `Some(None)` present but unreadable.
pub(crate) fn classify(call: Call, error: ApiError, retry_after: Option<Option<u64>>) -> Error {
    let code = error.effective_code();
    if call == Call::Send {
        match code {
            // Both capacity refusals are resource_exhausted; Retry-After
            // is what tells a rate limit from a full queue.
            Code::ResourceExhausted => {
                return match retry_after {
                    Some(seconds) => Error::RateLimited {
                        retry_after: seconds.map(Duration::from_secs),
                        error,
                    },
                    None => Error::BacklogFull(error),
                }
            }
            Code::FailedPrecondition => return Error::SuppressedRecipient(error),
            Code::AlreadyExists => return Error::IdempotencyKeyConflict(error),
            _ => {}
        }
    }
    match code {
        Code::Unauthenticated | Code::PermissionDenied => Error::Auth(error),
        _ => Error::Api(error),
    }
}

/// The longest message an [`ApiError`] carries.
const MAX_MESSAGE: usize = 4 * 1024;

/// Read a Connect error body, `{"code": ..., "message": ...}`. A body that
/// is not one still makes an error: the status alone is worth reporting.
pub(crate) fn decode(body: &[u8], status: u16) -> ApiError {
    let mut code = Code::None;
    let mut message = String::new();
    let parsed = crate::json::object(body, |key, value| {
        if let crate::json::Value::Str(text) = value {
            if key.is("code") {
                code = Code::from_name(&text.text());
            } else if key.is("message") {
                message = text.text().into_owned();
            }
        }
        Ok(())
    });
    if parsed.is_err() {
        code = Code::None;
        message.clear();
    }
    if message.is_empty() {
        message = String::from_utf8_lossy(body).trim().to_owned();
    }
    if message.len() > MAX_MESSAGE {
        let mut cut = MAX_MESSAGE;
        while !message.is_char_boundary(cut) {
            cut -= 1;
        }
        message.truncate(cut);
        message.push('…');
    }
    ApiError {
        code,
        message,
        status,
    }
}

/// Read a `Retry-After` header as whole seconds.
pub(crate) fn retry_after(value: &str) -> Option<u64> {
    value.trim().parse::<u64>().ok()
}

#[cfg(test)]
mod tests {
    #![allow(clippy::unwrap_used, clippy::panic)]

    use super::*;

    fn refusal(code: &str, status: u16) -> ApiError {
        decode(
            format!(r#"{{"code":"{code}","message":"why"}}"#).as_bytes(),
            status,
        )
    }

    #[test]
    fn a_send_refusal_by_code() {
        let limited = classify(
            Call::Send,
            refusal("resource_exhausted", 429),
            Some(Some(7)),
        );
        assert!(
            matches!(limited, Error::RateLimited { retry_after: Some(d), .. } if d == Duration::from_secs(7))
        );
        let unreadable = classify(Call::Send, refusal("resource_exhausted", 429), Some(None));
        assert!(matches!(
            unreadable,
            Error::RateLimited {
                retry_after: None,
                ..
            }
        ));
        let full = classify(Call::Send, refusal("resource_exhausted", 429), None);
        assert!(matches!(full, Error::BacklogFull(_)));
        assert!(matches!(
            classify(Call::Send, refusal("failed_precondition", 400), None),
            Error::SuppressedRecipient(_)
        ));
        assert!(matches!(
            classify(Call::Send, refusal("already_exists", 409), None),
            Error::IdempotencyKeyConflict(_)
        ));
        assert!(matches!(
            classify(Call::Send, refusal("permission_denied", 403), None),
            Error::Auth(_)
        ));
        let aborted = classify(Call::Send, refusal("aborted", 409), None);
        assert!(aborted.is_unknown_outcome());
        let unknown = classify(Call::Send, refusal("unknown", 500), None);
        assert!(matches!(unknown, Error::Api(ref e) if e.code == Code::Unknown));
        assert!(!unknown.is_unknown_outcome());
    }

    #[test]
    fn the_same_code_elsewhere_is_not_a_send_refusal() {
        assert!(matches!(
            classify(Call::Other, refusal("failed_precondition", 400), None),
            Error::Api(_)
        ));
        assert!(matches!(
            classify(
                Call::Other,
                refusal("resource_exhausted", 429),
                Some(Some(1))
            ),
            Error::Api(_)
        ));
        assert!(matches!(
            classify(Call::Other, refusal("unauthenticated", 401), None),
            Error::Auth(_)
        ));
    }

    #[test]
    fn a_proxy_page_is_classified_by_its_status() {
        let page = decode(b"<html>Too Many Requests</html>", 429);
        assert_eq!(page.code, Code::None);
        assert_eq!(page.message, "<html>Too Many Requests</html>");
        assert!(matches!(
            classify(Call::Send, page, Some(Some(3))),
            Error::RateLimited { .. }
        ));
        assert!(matches!(
            classify(Call::Other, decode(b"", 401), None),
            Error::Auth(_)
        ));
        let long = "é".repeat(MAX_MESSAGE);
        let cut = decode(long.as_bytes(), 502);
        assert!(cut.message.len() <= MAX_MESSAGE + '…'.len_utf8());
        assert!(cut.message.ends_with('…'));
    }

    #[test]
    fn every_code_reads_back() {
        for name in [
            "canceled",
            "unknown",
            "invalid_argument",
            "deadline_exceeded",
            "not_found",
            "already_exists",
            "permission_denied",
            "resource_exhausted",
            "failed_precondition",
            "aborted",
            "out_of_range",
            "unimplemented",
            "internal",
            "unavailable",
            "data_loss",
            "unauthenticated",
        ] {
            assert_eq!(Code::from_name(name).as_str(), name);
        }
        assert_eq!(Code::from_name("teapot"), Code::None);
        assert_eq!(retry_after(" 30 "), Some(30));
        assert_eq!(retry_after("Wed, 21 Oct 2015 07:28:00 GMT"), None);
    }
}
