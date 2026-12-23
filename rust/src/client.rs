//! The client: the gateway's Connect JSON procedures over HTTP/1.1, on the
//! kinetio runtime.
//!
//! A [`Client`] belongs to the core that made it, as everything on a
//! thread-per-core runtime does: make one per core and keep it. It keeps
//! a few connections to the gateway, each with its own request and
//! response buffers, so once they have grown to the size of the traffic a
//! send allocates nothing.

use std::cell::RefCell;
use std::rc::Rc;
use std::time::{Duration, Instant};

use kinetio_http_io::time::{sleep, timeout};
use kinetio_http_io::{ClientConn, ClientError, ConnError};
pub use kinetio_http_tls::ClientConfig as TlsConfig;

use crate::error::{classify, decode, retry_after as parse_retry_after, Call, Transport};
use crate::json::{self, Object, Value};
use crate::types::FromJson;
use crate::{Error, Message, ProviderType, Status};

/// How long one request may take, connecting included, by default.
/// Generous, because the gateway writes a message to its outbox before
/// answering, but finite.
pub const DEFAULT_TIMEOUT: Duration = Duration::from_secs(30);

/// The largest response read. A send's answer is a message id and a
/// status; anything near this is a proxy's page, not the gateway.
const MAX_RESPONSE: usize = 1 << 20;
/// The largest readiness answer read.
const MAX_READY: usize = 64 << 10;

const SEND: &str = "/panmail.v1.EmailService/SendEmail";
const LIST_PROVIDERS: &str = "/panmail.v1.EmailProviderService/ListEmailProviders";
const CHECK_SUPPRESSION: &str = "/panmail.v1.SuppressionService/CheckSuppression";
const REMOVE_SUPPRESSION: &str = "/panmail.v1.SuppressionService/RemoveSuppression";
const READY: &str = "/readyz";

/// Providers asked for per page, and the most pages followed.
const PROVIDER_PAGE: u64 = 50;
const MAX_PROVIDER_PAGES: usize = 200;

/// Settings for a [`Client`].
#[must_use]
pub struct ClientBuilder {
    base_url: String,
    api_key: String,
    timeout: Duration,
    idle_timeout: Duration,
    max_idle: usize,
    rate_limit_retries: u32,
    transport_retries: u32,
    headers: Vec<(String, String)>,
    tls: Option<TlsConfig>,
}

impl std::fmt::Debug for ClientBuilder {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        // Never the key.
        f.debug_struct("ClientBuilder")
            .field("base_url", &self.base_url)
            .field("timeout", &self.timeout)
            .finish_non_exhaustive()
    }
}

impl ClientBuilder {
    /// Bound each request, connecting included. A send that waits out a
    /// rate limit or repeats an unknown outcome makes several requests;
    /// wrap the call in `kinetio::time::timeout` to bound the whole.
    pub fn timeout(mut self, timeout: Duration) -> ClientBuilder {
        if !timeout.is_zero() {
            self.timeout = timeout;
        }
        self
    }

    /// How long an unused connection is kept. The default, 30 seconds, is
    /// well inside the gateway's own 120.
    pub fn idle_timeout(mut self, idle: Duration) -> ClientBuilder {
        self.idle_timeout = idle;
        self
    }

    /// How many unused connections are kept (default 16). Requests made
    /// at the same time each take one; past this many, the extra ones are
    /// closed when they finish.
    pub fn max_idle_connections(mut self, n: usize) -> ClientBuilder {
        self.max_idle = n;
        self
    }

    /// Wait out up to `n` rate-limit refusals of a send, sleeping for the
    /// delay the gateway asks each time. Off by default: it is the one
    /// refusal where the message was certainly not accepted, so repeating
    /// it is safe, but it makes a send block for as long as the gateway
    /// asks, which a caller should choose rather than inherit.
    pub fn rate_limit_retries(mut self, n: u32) -> ClientBuilder {
        self.rate_limit_retries = n;
        self
    }

    /// Repeat up to `n` times a send whose outcome is unknown (a dropped
    /// connection, a timeout, a response cut off, or the gateway's
    /// `aborted`), but only a send with an
    /// [`idempotency_key`](Message::idempotency_key): the gateway answers a
    /// repeated key with the message it already accepted, so asking again
    /// is how the caller learns what happened. Each repeat waits first, a
    /// tenth of a second doubling to at most two. Off by default, and only
    /// safe against a gateway known to honour keys.
    pub fn transport_retries(mut self, n: u32) -> ClientBuilder {
        self.transport_retries = n;
        self
    }

    /// Send an extra header with every request: a tracing header, or what
    /// a proxy in front of the gateway asks for. Checked by
    /// [`ClientBuilder::build`]. The API key is not settable this way, and
    /// `Content-Type` is the client's.
    pub fn header(mut self, name: &str, value: &str) -> ClientBuilder {
        self.headers.push((name.to_owned(), value.to_owned()));
        self
    }

    /// Trust these root certificates instead of the system's.
    pub fn tls(mut self, config: TlsConfig) -> ClientBuilder {
        self.tls = Some(config);
        self
    }

    /// Check the settings and make the client.
    ///
    /// # Errors
    /// [`Error::Config`]: the base URL is not an `https` URL (or `http`
    /// to a loopback host), carries credentials, a query or a fragment;
    /// the API key is empty or not a header value; a header is invalid;
    /// or, for `https`, no system root certificates were found.
    pub fn build(self) -> Result<Client, Error> {
        let endpoint = Endpoint::parse(&self.base_url)?;
        if self.api_key.is_empty() {
            return Err(Error::Config("an api key is required".into()));
        }
        if !valid_value(&self.api_key) {
            return Err(Error::Config(
                "the api key contains a character a header value may not".into(),
            ));
        }
        let mut extra = Vec::new();
        for (name, value) in &self.headers {
            if name.is_empty() || !name.bytes().all(is_token) {
                return Err(Error::Config(format!(
                    "header name {name:?} contains a character a header name may not"
                )));
            }
            if !valid_value(value) {
                return Err(Error::Config(format!(
                    "the value of header {name:?} contains a control character; \
                     a carriage return or newline there would add a header of its own"
                )));
            }
            let lower = name.to_ascii_lowercase();
            if matches!(
                lower.as_str(),
                "host" | "content-length" | "transfer-encoding" | "connection" | "upgrade"
            ) {
                return Err(Error::Config(format!(
                    "header {name:?} is the client's to set"
                )));
            }
            // The key has one source, and the body's type is the client's.
            if lower == "x-api-key" || lower == "content-type" {
                continue;
            }
            extra.extend_from_slice(name.as_bytes());
            extra.extend_from_slice(b": ");
            extra.extend_from_slice(value.as_bytes());
            extra.extend_from_slice(b"\r\n");
        }

        let tls = match (endpoint.secure, self.tls) {
            (false, _) => None,
            (true, Some(config)) => Some(config),
            (true, None) => Some(TlsConfig::system().map_err(|error| {
                Error::Config(format!("no root certificates to trust: {error}"))
            })?),
        };

        let mut common = Vec::new();
        common.extend_from_slice(b"host: ");
        common.extend_from_slice(endpoint.authority.as_bytes());
        common.extend_from_slice(b"\r\nuser-agent: panmail-rust/");
        common.extend_from_slice(env!("CARGO_PKG_VERSION").as_bytes());
        common.extend_from_slice(b"\r\n");
        common.extend_from_slice(&extra);
        let mut keyed = common.clone();
        keyed.extend_from_slice(b"content-type: application/json\r\nx-api-key: ");
        keyed.extend_from_slice(self.api_key.as_bytes());
        keyed.extend_from_slice(b"\r\n");

        Ok(Client {
            inner: Rc::new(Inner {
                endpoint,
                tls,
                keyed,
                unkeyed: common,
                timeout: self.timeout,
                idle_timeout: self.idle_timeout,
                max_idle: self.max_idle,
                rate_limit_retries: self.rate_limit_retries,
                transport_retries: self.transport_retries,
                idle: RefCell::new(Vec::new()),
            }),
        })
    }
}

/// RFC 9110's token: what a header name is.
fn is_token(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b"!#$%&'*+-.^_`|~".contains(&b)
}

/// A header value: no control character but tab.
fn valid_value(value: &str) -> bool {
    value
        .bytes()
        .all(|b| b == b'\t' || (b >= 0x20 && b != 0x7f))
}

/// Where the gateway is.
struct Endpoint {
    secure: bool,
    /// Without brackets, for connecting.
    host: String,
    port: u16,
    /// For the `host` header: brackets, and the port when not the default.
    authority: String,
    /// A path the gateway is mounted under, without a trailing slash.
    prefix: String,
}

impl Endpoint {
    fn parse(url: &str) -> Result<Endpoint, Error> {
        let config = |why: String| Err(Error::Config(why));
        if url.is_empty() {
            return config("a base url is required".into());
        }
        let lower = url.get(..8).unwrap_or(url).to_ascii_lowercase();
        let (secure, rest) = if lower.starts_with("https://") {
            (true, url.get(8..).unwrap_or(""))
        } else if lower.starts_with("http://") {
            (false, url.get(7..).unwrap_or(""))
        } else {
            return config(format!(
                "base url needs an http or https scheme, got {url:?}"
            ));
        };
        if rest.contains(['?', '#']) || !rest.bytes().all(|b| (0x21..=0x7e).contains(&b)) {
            return config(format!(
                "base url {url:?} must be the gateway's origin, without a query or fragment"
            ));
        }
        let (authority, path) = rest.split_at(rest.find('/').unwrap_or(rest.len()));
        if authority.contains('@') {
            return config(
                "base url must not carry credentials; the api key authenticates, \
                 and a password in the url ends up in logs"
                    .into(),
            );
        }
        let (host, port) = if let Some(bracketed) = authority.strip_prefix('[') {
            let Some((host, after)) = bracketed.split_once(']') else {
                return config(format!("base url has an unclosed IPv6 address: {url:?}"));
            };
            (host, after.strip_prefix(':'))
        } else {
            match authority.split_once(':') {
                Some((host, port)) => (host, Some(port)),
                None => (authority, None),
            }
        };
        if host.is_empty() {
            return config(format!("base url has no host: {url:?}"));
        }
        let default = if secure { 443 } else { 80 };
        let port = match port {
            None | Some("") => default,
            Some(port) => match port.parse::<u16>() {
                Ok(port) if port > 0 => port,
                _ => return config(format!("base url has an invalid port: {url:?}")),
            },
        };
        // The key is a tenant-wide credential, and http puts it on the wire
        // in the clear. Loopback is exempt: that is how a gateway is
        // developed against, with no network to listen on.
        if !secure && !is_loopback(host) {
            return config(format!(
                "base url {url:?} uses http, which would send the api key in cleartext; \
                 use https, or http only against a loopback host"
            ));
        }
        let bracketed = if host.contains(':') {
            format!("[{host}]")
        } else {
            host.to_owned()
        };
        let authority = if port == default {
            bracketed
        } else {
            format!("{bracketed}:{port}")
        };
        Ok(Endpoint {
            secure,
            host: host.to_owned(),
            port,
            authority,
            prefix: path.trim_end_matches('/').to_owned(),
        })
    }
}

/// Whether `host` is this machine: `localhost`, 127.0.0.0/8 or ::1.
fn is_loopback(host: &str) -> bool {
    if host.eq_ignore_ascii_case("localhost") {
        return true;
    }
    host.parse::<std::net::IpAddr>()
        .is_ok_and(|ip| ip.is_loopback())
}

struct Inner {
    endpoint: Endpoint,
    tls: Option<TlsConfig>,
    /// Header lines for the API's procedures, key included.
    keyed: Vec<u8>,
    /// Header lines for the readiness check, which takes no key.
    unkeyed: Vec<u8>,
    timeout: Duration,
    idle_timeout: Duration,
    max_idle: usize,
    rate_limit_retries: u32,
    transport_retries: u32,
    idle: RefCell<Vec<Pooled>>,
}

/// A connection and the buffers that go with it.
struct Pooled {
    conn: ClientConn,
    request: Vec<u8>,
    body: Vec<u8>,
    since: Instant,
}

/// Sends mail through a panmail gateway. Cheap to clone; clones share
/// connections. It belongs to the core that made it.
///
/// ```no_run
/// # async fn demo() -> Result<(), panmail::Error> {
/// let client = panmail::Client::builder("https://mail.example.com", "pm_live_...").build()?;
/// let result = client
///     .send(&panmail::Message {
///         provider_id: "3f1c2b7a-0000-4000-8000-000000000001",
///         from: "noreply@example.com",
///         to: &["someone@example.org"],
///         subject: "Your receipt",
///         text: "Thanks for your order.",
///         ..panmail::Message::default()
///     })
///     .await?;
/// println!("{} {}", result.message_id(), result.status());
/// # Ok(())
/// # }
/// ```
#[derive(Clone)]
pub struct Client {
    inner: Rc<Inner>,
}

impl std::fmt::Debug for Client {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Client")
            .field("gateway", &self.inner.endpoint.authority)
            .finish_non_exhaustive()
    }
}

/// What the gateway accepted.
#[derive(Clone, Copy, PartialEq, Eq)]
pub struct SendResult {
    id: [u8; MAX_MESSAGE_ID],
    id_len: u8,
    status: Status,
}

/// The longest message id kept. The gateway's are UUIDs.
const MAX_MESSAGE_ID: usize = 128;

impl SendResult {
    /// Identifies the message for the rest of its life: delivery events,
    /// webhooks and the analytics pages are keyed by it. Store it next to
    /// whatever prompted the send.
    #[must_use]
    pub fn message_id(&self) -> &str {
        self.id
            .get(..usize::from(self.id_len))
            .and_then(|id| std::str::from_utf8(id).ok())
            .unwrap_or("")
    }

    /// [`Status::Pending`] for a queued message. It does not promise
    /// delivery: a held message is answered the same way.
    #[must_use]
    pub fn status(&self) -> Status {
        self.status
    }
}

impl std::fmt::Debug for SendResult {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("SendResult")
            .field("message_id", &self.message_id())
            .field("status", &self.status)
            .finish()
    }
}

/// A sending provider, as far as a sender needs it. The gateway clears
/// every credential before answering; this client reads nothing else.
#[derive(Clone, Debug, PartialEq, Eq)]
#[non_exhaustive]
pub struct Provider {
    /// What [`Message::provider_id`] takes.
    pub id: String,
    /// Its name on the dashboard.
    pub name: String,
    /// Its kind.
    pub kind: ProviderType,
    /// The From addresses it may send as: exact addresses or whole domains
    /// (`*@example.com`, not its subdomains), lower case. Empty means
    /// unrestricted.
    pub allowed_senders: Vec<String>,
}

/// Which providers [`Client::list_providers`] returns.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct ProviderFilter<'a> {
    /// Keeps providers whose name contains this, ignoring case.
    pub name: &'a str,
    /// Keeps one kind; [`ProviderType::Unspecified`] keeps all.
    pub kind: ProviderType,
}

/// Whether an address is on the tenant's suppression list.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
#[non_exhaustive]
pub struct SuppressionCheck {
    /// Whether a send to it would be refused.
    pub suppressed: bool,
    /// Why, as the gateway put it; empty when not suppressed.
    pub reason: String,
}

/// A response that has been read, holding its connection until dropped.
struct Lease<'c> {
    client: &'c Client,
    pooled: Option<Pooled>,
    status: u16,
}

impl Lease<'_> {
    fn body(&self) -> &[u8] {
        self.pooled.as_ref().map_or(&[], |p| p.conn.body())
    }
}

impl Drop for Lease<'_> {
    fn drop(&mut self) {
        if let Some(pooled) = self.pooled.take() {
            self.client.put_idle(pooled);
        }
    }
}

/// How one exchange is made.
#[derive(Clone, Copy)]
struct Exchange {
    path: &'static str,
    keyed: bool,
    call: Call,
    /// Safe to repeat on a fresh connection when an idle one turned out
    /// to be closed. Never a send: the gateway may have read it.
    repeatable: bool,
    max: usize,
    /// Hand back any status rather than classifying the refusals.
    any_status: bool,
}

impl Client {
    /// Settings for a client of the gateway at `base_url`, the gateway's
    /// origin (`https://mail.example.com`), authenticating with `api_key`.
    pub fn builder(base_url: &str, api_key: &str) -> ClientBuilder {
        ClientBuilder {
            base_url: base_url.to_owned(),
            api_key: api_key.to_owned(),
            timeout: DEFAULT_TIMEOUT,
            idle_timeout: Duration::from_secs(30),
            max_idle: 16,
            rate_limit_retries: 0,
            transport_retries: 0,
            headers: Vec::new(),
            tls: None,
        }
    }

    /// Queue a message, returning once the gateway has it on disk.
    ///
    /// Success means the gateway accepted responsibility for the message,
    /// not that it was delivered: that is reported afterwards through
    /// events and webhooks, keyed by [`SendResult::message_id`]. Nor that
    /// it will be: a held message is answered identically.
    ///
    /// Once the client's connections and buffers are warm, a send
    /// allocates nothing.
    ///
    /// # Errors
    /// A refusal to act on ([`Error::RateLimited`], [`Error::BacklogFull`],
    /// [`Error::SuppressedRecipient`], [`Error::IdempotencyKeyConflict`],
    /// [`Error::Auth`], [`Error::Api`]), a message refused before sending
    /// ([`Error::InvalidMessage`]), or [`Error::UnknownOutcome`]: a send
    /// that did not complete is not repeated unless it has an idempotency
    /// key and the client has
    /// [`transport_retries`](ClientBuilder::transport_retries).
    pub async fn send(&self, message: &Message<'_>) -> Result<SendResult, Error> {
        message.validate()?;
        let keyed = !message.idempotency_key.is_empty();
        let exchange = Exchange {
            path: SEND,
            keyed: true,
            call: Call::Send,
            repeatable: false,
            max: MAX_RESPONSE,
            any_status: false,
        };
        let (mut limited, mut unknown) = (0u32, 0u32);
        loop {
            let error = match self.exchange(exchange, |out| message.encode(out)).await {
                Ok(lease) => return decode_send(lease.body()),
                Err(error) => error,
            };
            let wait = match &error {
                Error::RateLimited {
                    retry_after: Some(wait),
                    ..
                } if limited < self.inner.rate_limit_retries && !wait.is_zero() => {
                    limited += 1;
                    *wait
                }
                error
                    if keyed
                        && unknown < self.inner.transport_retries
                        && error.is_unknown_outcome() =>
                {
                    let wait = backoff(unknown);
                    unknown += 1;
                    wait
                }
                _ => return Err(error),
            };
            sleep(wait).await;
        }
    }

    /// Every provider the key can see that matches `filter`, newest first,
    /// read page by page to the end. The key needs `providers:read`.
    ///
    /// The kind is checked again here, because the gateway ignores an enum
    /// name it does not know rather than refusing it. A page token handed
    /// out twice, or more than 200 pages, is an error rather than a list
    /// that looks complete.
    ///
    /// # Errors
    /// [`Error::Auth`], [`Error::Api`], [`Error::UnknownOutcome`] or
    /// [`Error::InvalidResponse`].
    pub async fn list_providers(
        &self,
        filter: &ProviderFilter<'_>,
    ) -> Result<Vec<Provider>, Error> {
        let exchange = Exchange {
            path: LIST_PROVIDERS,
            keyed: true,
            call: Call::Other,
            repeatable: true,
            max: MAX_RESPONSE,
            any_status: false,
        };
        let want = match filter.kind {
            ProviderType::Unspecified => None,
            kind => Some(kind),
        };
        let mut providers: Vec<Provider> = Vec::new();
        let mut followed: Vec<String> = Vec::new();
        let mut token = String::new();
        for _ in 0..MAX_PROVIDER_PAGES {
            let lease = self
                .exchange(exchange, |out| {
                    let mut o = Object::new(out);
                    o.u64("pageSize", PROVIDER_PAGE);
                    o.str_nonempty("pageToken", &token);
                    o.str_nonempty("name", filter.name);
                    if let Some(kind) = want {
                        o.str("type", kind.as_str());
                    }
                    o.finish();
                })
                .await?;
            let next = decode_providers(lease.body(), want, &mut providers)?;
            drop(lease);
            match next {
                None => return Ok(providers),
                Some(next) if followed.contains(&next) => {
                    return Err(Error::InvalidResponse(
                        "the gateway handed out the same page token twice",
                    ))
                }
                Some(next) => {
                    followed.push(next.clone());
                    token = next;
                }
            }
        }
        Err(Error::InvalidResponse(
            "the gateway was still paging after 200 pages of 50 providers; \
             narrow the list with a name or kind filter",
        ))
    }

    /// Whether `address` is on the tenant's suppression list.
    ///
    /// # Errors
    /// [`Error::InvalidMessage`] for an empty address, or what the call
    /// returned.
    pub async fn check_suppression(&self, address: &str) -> Result<SuppressionCheck, Error> {
        let lease = self.suppression(CHECK_SUPPRESSION, address).await?;
        let mut check = SuppressionCheck::default();
        json::object(lease.body(), |key, value| {
            match value {
                Value::Bool(b) if key.is("isSuppressed") => check.suppressed = b,
                Value::Str(s) if key.is("reason") => check.reason = s.text().into_owned(),
                _ => {}
            }
            Ok(())
        })
        .map_err(|why| Error::InvalidResponse(why.0))?;
        Ok(check)
    }

    /// Lift a suppression, so `address` can be sent to again.
    ///
    /// # Errors
    /// [`Error::InvalidMessage`] for an empty address, or what the call
    /// returned.
    pub async fn remove_suppression(&self, address: &str) -> Result<(), Error> {
        let lease = self.suppression(REMOVE_SUPPRESSION, address).await?;
        json::validate(lease.body()).map_err(|why| Error::InvalidResponse(why.0))?;
        Ok(())
    }

    async fn suppression(&self, path: &'static str, address: &str) -> Result<Lease<'_>, Error> {
        if address.is_empty() {
            return Err(Error::InvalidMessage("an email address is required".into()));
        }
        let exchange = Exchange {
            path,
            keyed: true,
            call: Call::Other,
            repeatable: path == CHECK_SUPPRESSION,
            max: MAX_RESPONSE,
            any_status: false,
        };
        self.exchange(exchange, |out| {
            let mut o = Object::new(out);
            o.str("email", address);
            o.finish();
        })
        .await
    }

    /// Ask the gateway whether it is ready to take mail: `POST /readyz`,
    /// which takes no key.
    ///
    /// # Errors
    /// [`Error::NotReady`] with what it reported, [`Error::Api`] for any
    /// other answer, [`Error::InvalidResponse`] for a 200 that is not a
    /// readiness answer (a gateway too old to have one, or something in
    /// front of it), or [`Error::UnknownOutcome`].
    pub async fn ready(&self) -> Result<(), Error> {
        let exchange = Exchange {
            path: READY,
            keyed: false,
            call: Call::Other,
            repeatable: true,
            max: MAX_READY,
            any_status: true,
        };
        let lease = self.exchange(exchange, |_| {}).await?;
        let (status, body) = (lease.status, lease.body());
        let mut state = String::new();
        let mut failed = Vec::new();
        let decoded = json::object(body, |key, value| {
            match value {
                Value::Str(s) if key.is("status") => state = s.text().into_owned(),
                Value::Array(items) if key.is("failed") => json::array(items, |item| {
                    if let Value::Str(s) = item {
                        failed.push(s.text().into_owned());
                    }
                    Ok(())
                })?,
                _ => {}
            }
            Ok(())
        })
        .is_ok()
            && !state.is_empty();
        match (status, decoded) {
            (200, true) if state == "ready" => Ok(()),
            (200, _) => Err(Error::InvalidResponse(
                "/readyz answered 200 without a readiness answer; the gateway may be too old \
                 to have one, or something in front of it served the path",
            )),
            (503, true) => Err(Error::NotReady { state, failed }),
            _ => Err(Error::Api(decode(body, status))),
        }
    }

    /// One exchange with the gateway, on an idle connection or a new one.
    async fn exchange(
        &self,
        how: Exchange,
        encode: impl FnOnce(&mut Vec<u8>),
    ) -> Result<Lease<'_>, Error> {
        let inner = &self.inner;
        let mut encode = Some(encode);
        let mut pooled = self.take_idle();
        let mut carried: Option<Vec<u8>> = None;
        let mut retried = false;
        loop {
            let mut retry_after: Option<Option<u64>> = None;
            let attempt = timeout(inner.timeout, async {
                let mut p = match pooled.take() {
                    Some(p) => p,
                    None => self.dial().await?,
                };
                if let Some(body) = carried.take() {
                    p.body = body;
                } else if let Some(encode) = encode.take() {
                    p.body.clear();
                    encode(&mut p.body);
                }
                self.write_request(&mut p, how);
                let result = p
                    .conn
                    .round_trip(&mut p.request, false, how.max, |name, value| {
                        if name.eq_ignore_ascii_case("retry-after") {
                            retry_after = Some(parse_retry_after(value));
                        }
                    })
                    .await;
                Ok::<_, Error>((p, result))
            })
            .await;
            let (mut p, result) = match attempt {
                Err(_elapsed) => return Err(Error::UnknownOutcome(Transport::TimedOut)),
                Ok(Err(error)) => return Err(error),
                Ok(Ok(done)) => done,
            };
            let response = match result {
                Ok(response) => response,
                Err(ConnError { stale: true, .. }) if how.repeatable && !retried => {
                    // An idle connection the gateway had closed: once more,
                    // on a new one, for a request that is safe to repeat.
                    retried = true;
                    carried = Some(std::mem::take(&mut p.body));
                    continue;
                }
                // A refusal whose body ran past the bound is still a
                // refusal: its status and headers say which, as a proxy's
                // long error page for a 429 does.
                Err(ConnError {
                    error: ClientError::TooLarge,
                    status: Some(status),
                    ..
                }) if status.as_u16() != 200 && !how.any_status => {
                    let status = status.as_u16();
                    return Err(match status {
                        300..=399 => Error::Redirected { status },
                        _ => classify(how.call, decode(b"", status), retry_after),
                    });
                }
                Err(error) => return Err(Error::UnknownOutcome(transport(error.error))),
            };
            let status = response.status.as_u16();
            let lease = Lease {
                client: self,
                pooled: Some(p),
                status,
            };
            return match status {
                _ if how.any_status => Ok(lease),
                200 => Ok(lease),
                300..=399 => Err(Error::Redirected { status }),
                _ => Err(classify(
                    how.call,
                    decode(lease.body(), status),
                    retry_after,
                )),
            };
        }
    }

    fn write_request(&self, p: &mut Pooled, how: Exchange) {
        let inner = &self.inner;
        let r = &mut p.request;
        r.clear();
        r.extend_from_slice(b"POST ");
        r.extend_from_slice(inner.endpoint.prefix.as_bytes());
        r.extend_from_slice(how.path.as_bytes());
        r.extend_from_slice(b" HTTP/1.1\r\n");
        r.extend_from_slice(if how.keyed {
            &inner.keyed
        } else {
            &inner.unkeyed
        });
        r.extend_from_slice(b"content-length: ");
        json::write_u64(r, p.body.len() as u64);
        r.extend_from_slice(b"\r\n\r\n");
        r.extend_from_slice(&p.body);
    }

    async fn dial(&self) -> Result<Pooled, Error> {
        let inner = &self.inner;
        let endpoint = &inner.endpoint;
        let conn = ClientConn::connect(
            &endpoint.host,
            endpoint.port,
            inner.tls.as_ref(),
            inner.timeout,
        )
        .await
        .map_err(|error| Error::UnknownOutcome(transport(error)))?;
        Ok(Pooled {
            conn,
            request: Vec::with_capacity(1024),
            body: Vec::with_capacity(1024),
            since: Instant::now(),
        })
    }

    fn take_idle(&self) -> Option<Pooled> {
        let mut idle = self.inner.idle.borrow_mut();
        let now = Instant::now();
        while let Some(p) = idle.pop() {
            if now.saturating_duration_since(p.since) < self.inner.idle_timeout {
                return Some(p);
            }
        }
        None
    }

    fn put_idle(&self, mut p: Pooled) {
        if !p.conn.is_reusable() {
            return;
        }
        let mut idle = self.inner.idle.borrow_mut();
        if idle.len() < self.inner.max_idle {
            // A large message grows the buffers; do not keep that forever.
            for buf in [&mut p.request, &mut p.body] {
                if buf.capacity() > 1 << 20 {
                    buf.shrink_to(64 << 10);
                }
            }
            p.since = Instant::now();
            idle.push(p);
        }
    }

    /// Unused connections being kept.
    #[must_use]
    pub fn idle_connections(&self) -> usize {
        self.inner.idle.borrow().len()
    }
}

fn transport(error: ClientError) -> Transport {
    match error {
        ClientError::Resolve(error) => Transport::Resolve(error),
        ClientError::Connect(error) | ClientError::Io(error) => Transport::Io(error),
        ClientError::Tls(error) => Transport::Tls(error),
        ClientError::TimedOut => Transport::TimedOut,
        _ => Transport::InvalidResponse,
    }
}

/// The wait before the nth repeat of a keyed send whose outcome was
/// unknown: a tenth of a second, doubling, at most two.
fn backoff(retried: u32) -> Duration {
    let millis = 100u64.saturating_mul(1u64 << retried.min(5));
    Duration::from_millis(millis.min(2000))
}

/// `{"messageId": "...", "status": "EMAIL_EVENT_TYPE_PENDING"}`.
pub(crate) fn decode_send(body: &[u8]) -> Result<SendResult, Error> {
    let mut result = SendResult {
        id: [0; MAX_MESSAGE_ID],
        id_len: 0,
        status: Status::Unspecified,
    };
    let mut too_long = false;
    json::object(body, |key, value| {
        match value {
            Value::Str(id) if key.is("messageId") => {
                let len = id.len();
                if len > MAX_MESSAGE_ID {
                    too_long = true;
                    return Ok(());
                }
                match id.borrowed() {
                    Some(text) => copy_id(&mut result, text.as_bytes()),
                    None => copy_id(&mut result, id.text().as_bytes()),
                }
            }
            value if key.is("status") => {
                result.status =
                    Status::from_json(value).ok_or(json::Malformed("status is not an enum"))?;
            }
            _ => {}
        }
        Ok(())
    })
    .map_err(|why| Error::InvalidResponse(why.0))?;
    if too_long {
        return Err(Error::InvalidResponse(
            "the message id is longer than 128 bytes",
        ));
    }
    Ok(result)
}

fn copy_id(result: &mut SendResult, id: &[u8]) {
    if let Some(slot) = result.id.get_mut(..id.len()) {
        slot.copy_from_slice(id);
        result.id_len = u8::try_from(id.len()).unwrap_or(0);
    }
}

/// One page of providers into `out`, keeping `want`'s kind and each id
/// once. Returns the next page token.
pub(crate) fn decode_providers(
    body: &[u8],
    want: Option<ProviderType>,
    out: &mut Vec<Provider>,
) -> Result<Option<String>, Error> {
    let mut next = None;
    json::object(body, |key, value| {
        match value {
            Value::Str(token) if key.is("nextPageToken") && token.len() > 0 => {
                next = Some(token.text().into_owned());
            }
            Value::Array(items) if key.is("providers") => json::array(items, |item| {
                let Value::Object(fields) = item else {
                    return Err(json::Malformed("a provider is not an object"));
                };
                let mut p = Provider {
                    id: String::new(),
                    name: String::new(),
                    kind: ProviderType::Unspecified,
                    allowed_senders: Vec::new(),
                };
                json::object(fields, |k, v| {
                    match v {
                        Value::Str(s) if k.is("id") => p.id = s.text().into_owned(),
                        Value::Str(s) if k.is("name") => p.name = s.text().into_owned(),
                        v if k.is("type") => {
                            p.kind = ProviderType::from_json(v)
                                .ok_or(json::Malformed("a provider type is not an enum"))?;
                        }
                        Value::Array(senders) if k.is("allowedSenders") => {
                            json::array(senders, |s| match s {
                                Value::Str(s) => {
                                    p.allowed_senders.push(s.text().into_owned());
                                    Ok(())
                                }
                                _ => Err(json::Malformed("an allowed sender is not a string")),
                            })?;
                        }
                        _ => {}
                    }
                    Ok(())
                })?;
                let wanted = want.is_none_or(|kind| kind == p.kind);
                if wanted && !out.iter().any(|seen| seen.id == p.id) {
                    out.push(p);
                }
                Ok(())
            })?,
            _ => {}
        }
        Ok(())
    })
    .map_err(|why| Error::InvalidResponse(why.0))?;
    Ok(next)
}

#[cfg(test)]
mod tests {
    #![allow(clippy::unwrap_used, clippy::panic, clippy::indexing_slicing)]

    use super::*;

    #[test]
    fn base_urls() {
        for ok in [
            "https://mail.example.com",
            "https://mail.example.com/",
            "HTTPS://mail.example.com:8443/panmail/",
            "http://localhost:8080",
            "http://127.0.0.1:8080",
            "http://127.1.2.3",
            "http://[::1]:8080",
        ] {
            assert!(Endpoint::parse(ok).is_ok(), "{ok}");
        }
        let e = Endpoint::parse("https://mail.example.com:8443/panmail/").unwrap();
        assert_eq!((e.host.as_str(), e.port), ("mail.example.com", 8443));
        assert_eq!(e.authority, "mail.example.com:8443");
        assert_eq!(e.prefix, "/panmail");
        let e = Endpoint::parse("http://[::1]:80").unwrap();
        assert_eq!((e.host.as_str(), e.authority.as_str()), ("::1", "[::1]"));
        for (bad, why) in [
            ("", "required"),
            ("mail.example.com", "scheme"),
            ("ftp://mail.example.com", "scheme"),
            ("http://mail.example.com", "cleartext"),
            ("http://10.0.0.1", "cleartext"),
            ("https://user:pass@mail.example.com", "credentials"),
            ("https://mail.example.com/?x=1", "query"),
            ("https://mail.example.com/#x", "query"),
            ("https://", "no host"),
            ("https://mail.example.com:99999", "port"),
            ("https://mail.example.com:0", "port"),
            ("https://[::1", "IPv6"),
            ("https://mail example.com", "origin"),
        ] {
            match Endpoint::parse(bad) {
                Err(Error::Config(text)) => assert!(text.contains(why), "{bad}: {text}"),
                Ok(_) => panic!("{bad} accepted"),
                Err(other) => panic!("{bad}: {other:?}"),
            }
        }
    }

    #[test]
    fn builder_refusals() {
        let local = "http://127.0.0.1:1";
        assert!(matches!(
            Client::builder(local, "").build(),
            Err(Error::Config(_))
        ));
        assert!(matches!(
            Client::builder(local, "key\r\nx: y").build(),
            Err(Error::Config(_))
        ));
        for (name, value) in [
            ("bad name", "v"),
            ("", "v"),
            ("x-trace", "a\nb"),
            ("Content-Length", "1"),
            ("Host", "elsewhere"),
            ("Transfer-Encoding", "chunked"),
        ] {
            let built = Client::builder(local, "k").header(name, value).build();
            assert!(matches!(built, Err(Error::Config(_))), "{name}");
        }
        // The key's own header and the body's type are dropped, not sent twice.
        let client = Client::builder(local, "k")
            .header("X-API-Key", "other")
            .header("content-type", "text/plain")
            .header("x-trace", "abc\tdef")
            .build()
            .unwrap();
        let keyed = String::from_utf8(client.inner.keyed.clone()).unwrap();
        assert_eq!(keyed.matches("x-api-key").count(), 1, "{keyed}");
        assert!(!keyed.contains("other") && !keyed.contains("text/plain"));
        assert!(keyed.contains("x-trace: abc\tdef\r\n"));
        let unkeyed = String::from_utf8(client.inner.unkeyed.clone()).unwrap();
        assert!(!unkeyed.contains("x-api-key"));
    }

    #[test]
    fn send_answers() {
        let r = decode_send(br#"{"messageId":"0193b2f1-aa","status":"EMAIL_EVENT_TYPE_PENDING"}"#)
            .unwrap();
        assert_eq!(
            (r.message_id(), r.status()),
            ("0193b2f1-aa", Status::Pending)
        );
        let r = decode_send(br#"{"status":12,"messageId":"id\u002d1","extra":{"x":[1]}}"#).unwrap();
        assert_eq!((r.message_id(), r.status()), ("id-1", Status::Pending));
        let r = decode_send(br#"{"messageId":"x"}"#).unwrap();
        assert_eq!(r.status(), Status::Unspecified);
        let r = decode_send(br#"{"messageId":"x","status":"EMAIL_EVENT_TYPE_NEW"}"#).unwrap();
        assert_eq!(r.status(), Status::Other(-1));
        let long = format!(r#"{{"messageId":"{}"}}"#, "x".repeat(129));
        assert!(matches!(
            decode_send(long.as_bytes()),
            Err(Error::InvalidResponse(_))
        ));
        assert!(decode_send(b"<html>").is_err());
        assert!(decode_send(br#"{"status":true}"#).is_err());
    }

    #[test]
    fn provider_pages() {
        let mut out = Vec::new();
        let next = decode_providers(
            br#"{"providers":[
                {"id":"a","name":"SES","type":"PROVIDER_TYPE_SES","allowedSenders":["*@example.com"],
                 "ses":{"region":"eu-west-1","accessKey":"AKIA"}},
                {"id":"b","name":"Old","type":3},
                {"id":"c","name":"Relay","type":"PROVIDER_TYPE_SMTP"},
                {"id":"a","name":"SES again","type":"PROVIDER_TYPE_SES"}
            ],"nextPageToken":"NTA="}"#,
            None,
            &mut out,
        )
        .unwrap();
        assert_eq!(next.as_deref(), Some("NTA="));
        assert_eq!(out.len(), 3);
        assert_eq!(out[0].allowed_senders, ["*@example.com"]);
        assert_eq!(out[1].kind, ProviderType::Other(3));
        let mut only_smtp = Vec::new();
        let next = decode_providers(
            br#"{"providers":[{"id":"a","type":"PROVIDER_TYPE_SES"},{"id":"c","type":"PROVIDER_TYPE_SMTP"},{"id":"d"}]}"#,
            Some(ProviderType::Smtp),
            &mut only_smtp,
        )
        .unwrap();
        assert_eq!(next, None);
        assert_eq!(only_smtp.len(), 1);
        assert_eq!(only_smtp[0].id, "c");
        assert!(decode_providers(br#"{"providers":[1]}"#, None, &mut out).is_err());
        assert!(decode_providers(br#"{"providers":[{"type":true}]}"#, None, &mut out).is_err());
    }

    #[test]
    fn backoff_doubles_to_two_seconds() {
        let waits: Vec<u64> = (0..7).map(|n| backoff(n).as_millis() as u64).collect();
        assert_eq!(waits, [100, 200, 400, 800, 1600, 2000, 2000]);
        assert_eq!(backoff(u32::MAX), Duration::from_secs(2));
    }
}
