//! The client against a fake gateway: what goes on the wire, how each
//! answer is classified, what is repeated and what is not, and that
//! nothing waits without a bound.

#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    clippy::indexing_slicing
)]

mod common;

use std::time::{Duration, Instant};

use common::{json, ok, refusal, run, Gateway, Reply, SENT};
use panmail::{Client, Code, Error, Message, ProviderFilter, ProviderType, Status, Transport};

const KEY: &str = "pm_test_key";

fn message() -> Message<'static> {
    Message {
        provider_id: "3f1c2b7a-0000-4000-8000-000000000001",
        from: "noreply@example.com",
        to: &["someone@example.org"],
        subject: "Your receipt",
        text: "Thanks for your order.",
        ..Message::default()
    }
}

fn client(gateway: &Gateway) -> Client {
    Client::builder(&gateway.url(), KEY)
        .timeout(Duration::from_secs(5))
        .build()
        .unwrap()
}

#[test]
fn a_send_is_one_post_of_the_wire_body() {
    let gateway = Gateway::start(|_, _| ok(SENT));
    run(async {
        let client = Client::builder(&format!("{}/gw/", gateway.url()), KEY)
            .header("X-Trace", "t-1")
            .build()
            .unwrap();
        let result = client.send(&message()).await.unwrap();
        assert_eq!(result.message_id(), "0193b2f1-0000-7000-8000-000000000001");
        assert_eq!(result.status(), Status::Pending);
    });
    let seen = gateway.seen();
    assert_eq!(seen.len(), 1);
    let request = &seen[0];
    assert_eq!(request.method, "POST");
    assert_eq!(request.path, "/gw/panmail.v1.EmailService/SendEmail");
    assert_eq!(request.header("x-api-key"), Some(KEY));
    assert_eq!(request.header("authorization"), None);
    assert_eq!(request.header("content-type"), Some("application/json"));
    assert_eq!(request.header("x-trace"), Some("t-1"));
    assert_eq!(request.header("idempotency-key"), None);
    assert_eq!(
        request.body,
        r#"{"providerId":"3f1c2b7a-0000-4000-8000-000000000001","from":"noreply@example.com","to":["someone@example.org"],"subject":"Your receipt","bodyText":"Thanks for your order."}"#
    );
}

#[test]
fn connections_are_kept_and_reused() {
    let gateway = Gateway::start(|_, _| ok(SENT));
    run(async {
        let client = client(&gateway);
        for _ in 0..10 {
            client.send(&message()).await.unwrap();
        }
        assert_eq!(client.idle_connections(), 1);
    });
    assert_eq!(gateway.connections(), 1);
}

#[test]
fn concurrent_sends_on_one_core_each_take_a_connection() {
    let gateway = Gateway::start(|_, _| ok(SENT));
    run(async {
        let client = client(&gateway);
        let m = message();
        let (a, b, c) = join3(client.send(&m), client.send(&m), client.send(&m)).await;
        assert!(a.is_ok() && b.is_ok() && c.is_ok());
        assert!(client.idle_connections() >= 1);
        // And afterwards they are reused, not multiplied.
        let before = gateway.connections();
        for _ in 0..5 {
            client.send(&m).await.unwrap();
        }
        assert_eq!(gateway.connections(), before);
    });
}

/// Poll three futures together on one task.
async fn join3<A: std::future::Future, B: std::future::Future, C: std::future::Future>(
    a: A,
    b: B,
    c: C,
) -> (A::Output, B::Output, C::Output) {
    let (mut a, mut b, mut c) = (Box::pin(a), Box::pin(b), Box::pin(c));
    let (mut ra, mut rb, mut rc) = (None, None, None);
    std::future::poll_fn(|cx| {
        use std::task::Poll;
        if ra.is_none() {
            if let Poll::Ready(v) = a.as_mut().poll(cx) {
                ra = Some(v);
            }
        }
        if rb.is_none() {
            if let Poll::Ready(v) = b.as_mut().poll(cx) {
                rb = Some(v);
            }
        }
        if rc.is_none() {
            if let Poll::Ready(v) = c.as_mut().poll(cx) {
                rc = Some(v);
            }
        }
        if ra.is_some() && rb.is_some() && rc.is_some() {
            Poll::Ready(())
        } else {
            Poll::Pending
        }
    })
    .await;
    (ra.unwrap(), rb.unwrap(), rc.unwrap())
}

#[test]
fn each_refusal_is_classified_by_what_to_do_about_it() {
    type Check = fn(&Error) -> bool;
    let cases: Vec<(Reply, Check)> = vec![
        (
            refusal(429, "resource_exhausted", "slow down", "retry-after: 7\r\n"),
            |e| matches!(e, Error::RateLimited { retry_after: Some(d), .. } if d.as_secs() == 7),
        ),
        (
            refusal(
                429,
                "resource_exhausted",
                "slow down",
                "retry-after: soon\r\n",
            ),
            |e| {
                matches!(
                    e,
                    Error::RateLimited {
                        retry_after: None,
                        ..
                    }
                )
            },
        ),
        (refusal(429, "resource_exhausted", "backlog", ""), |e| {
            matches!(e, Error::BacklogFull(_))
        }),
        (
            refusal(
                400,
                "failed_precondition",
                "recipient x is suppressed: hard bounce",
                "",
            ),
            |e| matches!(e, Error::SuppressedRecipient(a) if a.message.contains("hard bounce")),
        ),
        (
            refusal(409, "already_exists", "idempotency key reused", ""),
            |e| matches!(e, Error::IdempotencyKeyConflict(_)),
        ),
        (refusal(401, "unauthenticated", "bad key", ""), |e| {
            matches!(e, Error::Auth(_))
        }),
        (
            refusal(403, "permission_denied", "missing email:send", ""),
            |e| matches!(e, Error::Auth(_)),
        ),
        (
            refusal(400, "invalid_argument", "no such provider", ""),
            |e| matches!(e, Error::Api(a) if a.code == Code::InvalidArgument && a.status == 400),
        ),
        (refusal(500, "unknown", "storage", ""), |e| {
            matches!(e, Error::Api(a) if a.code == Code::Unknown) && !e.is_unknown_outcome()
        }),
        (refusal(409, "aborted", "in flight", ""), |e| {
            e.is_unknown_outcome()
        }),
        (
            Reply::Bytes(
                b"HTTP/1.1 502 Bad Gateway\r\ncontent-length: 11\r\n\r\n<html></html>"[..].to_vec(),
            ),
            |e| matches!(e, Error::UnknownOutcome(_) | Error::Api(_)),
        ),
        (
            Reply::Bytes(
                b"HTTP/1.1 429 Too Many\r\nretry-after: 2\r\ncontent-length: 4\r\n\r\nslow"
                    .to_vec(),
            ),
            |e| matches!(e, Error::RateLimited { .. }),
        ),
        (
            json(302, "", "location: https://elsewhere.example/\r\n"),
            |e| matches!(e, Error::Redirected { status: 302 }),
        ),
        (ok("not json"), |e| matches!(e, Error::InvalidResponse(_))),
        (
            Reply::Bytes(
                format!("HTTP/1.1 200 OK\r\ncontent-length: {}\r\n\r\n", 2 << 20).into_bytes(),
            ),
            |e| matches!(e, Error::UnknownOutcome(Transport::InvalidResponse)),
        ),
        // A refusal cut short at the bound is still classified, from its
        // status and headers.
        (
            Reply::Bytes(
                format!(
                    "HTTP/1.1 429 Too Many\r\nretry-after: 4\r\ncontent-length: {}\r\n\r\n",
                    2 << 20
                )
                .into_bytes(),
            ),
            |e| matches!(e, Error::RateLimited { retry_after: Some(d), .. } if d.as_secs() == 4),
        ),
        (
            Reply::Bytes(
                format!(
                    "HTTP/1.1 403 Forbidden\r\ncontent-length: {}\r\n\r\n",
                    2 << 20
                )
                .into_bytes(),
            ),
            |e| matches!(e, Error::Auth(_)),
        ),
    ];
    let replies: Vec<_> = cases.iter().map(|_| ()).collect();
    let cases = std::sync::Mutex::new(cases);
    let checks: Vec<Check> = cases.lock().unwrap().iter().map(|(_, c)| *c).collect();
    let gateway = Gateway::start(move |_, n| {
        let mut cases = cases.lock().unwrap();
        std::mem::replace(&mut cases[n].0, Reply::Close)
    });
    run(async {
        let client = client(&gateway);
        for (i, check) in checks.iter().enumerate() {
            let error = client.send(&message()).await.unwrap_err();
            assert!(check(&error), "case {i}: {error:?}");
            // Every error formats.
            assert!(!error.to_string().is_empty());
        }
    });
    assert_eq!(
        gateway.seen().len(),
        replies.len(),
        "one request each, no repeats"
    );
}

#[test]
fn a_rate_limit_is_waited_out_only_when_asked() {
    let limited_then_ok = |_: &common::Seen, n: usize| {
        if n == 0 {
            refusal(429, "resource_exhausted", "slow", "retry-after: 1\r\n")
        } else {
            ok(SENT)
        }
    };
    let gateway = Gateway::start(limited_then_ok);
    run(async {
        let client = client(&gateway);
        let error = client.send(&message()).await.unwrap_err();
        assert!(matches!(error, Error::RateLimited { .. }));
    });
    assert_eq!(gateway.seen().len(), 1);

    let gateway = Gateway::start(limited_then_ok);
    run(async {
        let client = Client::builder(&gateway.url(), KEY)
            .rate_limit_retries(1)
            .build()
            .unwrap();
        let started = Instant::now();
        client.send(&message()).await.unwrap();
        assert!(started.elapsed() >= Duration::from_millis(900));
    });
    assert_eq!(gateway.seen().len(), 2);

    // A backlog refusal has no delay and is never waited out.
    let gateway = Gateway::start(|_, _| refusal(429, "resource_exhausted", "full", ""));
    run(async {
        let client = Client::builder(&gateway.url(), KEY)
            .rate_limit_retries(5)
            .build()
            .unwrap();
        assert!(matches!(
            client.send(&message()).await,
            Err(Error::BacklogFull(_))
        ));
    });
    assert_eq!(gateway.seen().len(), 1);
}

#[test]
fn an_unknown_outcome_is_repeated_only_with_a_key_and_when_asked() {
    // The first request is read and the connection dropped unanswered.
    let dropped_then_ok = |_: &common::Seen, n: usize| if n == 0 { Reply::Close } else { ok(SENT) };

    // No key: reported, never repeated, even with retries on.
    let gateway = Gateway::start(dropped_then_ok);
    run(async {
        let client = Client::builder(&gateway.url(), KEY)
            .transport_retries(3)
            .build()
            .unwrap();
        let error = client.send(&message()).await.unwrap_err();
        assert!(error.is_unknown_outcome(), "{error:?}");
    });
    assert_eq!(gateway.seen().len(), 1);

    // A key, but retries off: reported.
    let keyed = Message {
        idempotency_key: "order-1042/receipt",
        ..message()
    };
    let gateway = Gateway::start(dropped_then_ok);
    run(async {
        let client = client(&gateway);
        assert!(client.send(&keyed).await.unwrap_err().is_unknown_outcome());
    });
    assert_eq!(gateway.seen().len(), 1);

    // Both: asked again, with the same body and key.
    let gateway = Gateway::start(dropped_then_ok);
    run(async {
        let client = Client::builder(&gateway.url(), KEY)
            .transport_retries(2)
            .build()
            .unwrap();
        client.send(&keyed).await.unwrap();
    });
    let seen = gateway.seen();
    assert_eq!(seen.len(), 2);
    assert_eq!(seen[0].body, seen[1].body);
    assert!(seen[1]
        .body
        .contains(r#""idempotencyKey":"order-1042/receipt""#));

    // The gateway's `aborted` is the same question.
    let gateway = Gateway::start(|_, n| {
        if n < 2 {
            refusal(409, "aborted", "in flight", "")
        } else {
            ok(SENT)
        }
    });
    run(async {
        let client = Client::builder(&gateway.url(), KEY)
            .transport_retries(2)
            .build()
            .unwrap();
        client.send(&keyed).await.unwrap();
    });
    assert_eq!(gateway.seen().len(), 3);

    // A refusal is a known outcome and is not repeated this way.
    let gateway = Gateway::start(|_, _| refusal(500, "unknown", "storage", ""));
    run(async {
        let client = Client::builder(&gateway.url(), KEY)
            .transport_retries(2)
            .build()
            .unwrap();
        assert!(client.send(&keyed).await.is_err());
    });
    assert_eq!(gateway.seen().len(), 1);
}

#[test]
fn a_message_refused_here_never_reaches_the_gateway() {
    let gateway = Gateway::start(|_, _| ok(SENT));
    run(async {
        let client = client(&gateway);
        let bad = Message {
            to: &[],
            ..message()
        };
        assert!(matches!(
            client.send(&bad).await,
            Err(Error::InvalidMessage(_))
        ));
        assert!(matches!(
            client.check_suppression("").await,
            Err(Error::InvalidMessage(_))
        ));
    });
    assert!(gateway.seen().is_empty());
}

#[test]
fn a_silent_gateway_times_out_and_its_connection_is_not_reused() {
    let gateway = Gateway::start(|_, n| if n == 0 { Reply::Silent } else { ok(SENT) });
    run(async {
        let client = Client::builder(&gateway.url(), KEY)
            .timeout(Duration::from_millis(300))
            .build()
            .unwrap();
        let started = Instant::now();
        let error = client.send(&message()).await.unwrap_err();
        assert!(
            matches!(error, Error::UnknownOutcome(Transport::TimedOut)),
            "{error:?}"
        );
        assert!(started.elapsed() < Duration::from_secs(2));
        assert_eq!(client.idle_connections(), 0);
        client.send(&message()).await.unwrap();
    });
    assert_eq!(gateway.connections(), 2);
}

#[test]
fn a_send_dropped_part_way_closes_its_connection() {
    let gateway = Gateway::start(|_, n| if n == 0 { Reply::Silent } else { ok(SENT) });
    run(async {
        let client = client(&gateway);
        let m = message();
        let dropped = kinetio::time::timeout(Duration::from_millis(100), client.send(&m)).await;
        assert!(dropped.is_err());
        assert_eq!(client.idle_connections(), 0);
        client.send(&m).await.unwrap();
        assert_eq!(client.idle_connections(), 1);
    });
    assert_eq!(gateway.connections(), 2);
}

#[test]
fn an_idle_connection_the_gateway_closed() {
    // Each connection answers once and closes, as a gateway past its idle
    // timeout would.
    let once = |_: &common::Seen, _: usize| {
        Reply::BytesThenClose(
            format!(
                "HTTP/1.1 200 OK\r\ncontent-length: {}\r\n\r\n{}",
                r#"{"isSuppressed":false}"#.len(),
                r#"{"isSuppressed":false}"#
            )
            .into_bytes(),
        )
    };
    // A check is safe to repeat, so it is, on a new connection.
    let gateway = Gateway::start(once);
    run(async {
        let client = client(&gateway);
        client.check_suppression("a@example.org").await.unwrap();
        kinetio::time::sleep(Duration::from_millis(50)).await;
        client.check_suppression("a@example.org").await.unwrap();
    });
    assert_eq!(gateway.connections(), 2);

    // A send is not: the gateway may have read it.
    let gateway = Gateway::start(|_, _| {
        Reply::BytesThenClose(
            format!(
                "HTTP/1.1 200 OK\r\ncontent-length: {}\r\n\r\n{SENT}",
                SENT.len()
            )
            .into_bytes(),
        )
    });
    run(async {
        let client = client(&gateway);
        client.send(&message()).await.unwrap();
        kinetio::time::sleep(Duration::from_millis(50)).await;
        let second = client.send(&message()).await;
        // The connection was closed with the answer (no keep-alive was
        // promised), or found closed: either way never sent twice.
        if let Err(error) = second {
            assert!(error.is_unknown_outcome(), "{error:?}");
        }
    });
    assert!(gateway.seen().len() <= 2);
}

#[test]
fn an_unreachable_gateway() {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let port = listener.local_addr().unwrap().port();
    drop(listener);
    run(async {
        let client = Client::builder(&format!("http://127.0.0.1:{port}"), KEY)
            .build()
            .unwrap();
        let error = client.send(&message()).await.unwrap_err();
        assert!(
            matches!(error, Error::UnknownOutcome(Transport::Io(_))),
            "{error:?}"
        );
        assert!(std::error::Error::source(&error).is_some());
        let error = client.ready().await.unwrap_err();
        assert!(matches!(error, Error::UnknownOutcome(_)));
    });
}

#[test]
fn providers_are_read_to_the_end_and_filtered_again() {
    let gateway = Gateway::start(|seen, _| {
        if seen.body.contains(r#""pageToken":"NTA=""#) {
            ok(r#"{"providers":[
                {"id":"c","name":"Relay","type":"PROVIDER_TYPE_SMTP"},
                {"id":"b","name":"SES 2","type":"PROVIDER_TYPE_SES"}
            ]}"#)
        } else {
            ok(r#"{"providers":[
                {"id":"a","name":"SES","type":"PROVIDER_TYPE_SES","allowedSenders":["*@example.com"],"ses":{"region":"eu-west-1"}},
                {"id":"b","name":"SES 2","type":"PROVIDER_TYPE_SES"},
                {"id":"old","name":"Old","type":3}
            ],"nextPageToken":"NTA="}"#)
        }
    });
    run(async {
        let client = client(&gateway);
        let all = client
            .list_providers(&ProviderFilter::default())
            .await
            .unwrap();
        let ids: Vec<&str> = all.iter().map(|p| p.id.as_str()).collect();
        assert_eq!(ids, ["a", "b", "old", "c"]);
        assert_eq!(all[0].allowed_senders, ["*@example.com"]);
        assert_eq!(all[2].kind, ProviderType::Other(3));

        // The gateway here ignores the filter, as one ignores a misspelt
        // enum name; the client filters again.
        let smtp = client
            .list_providers(&ProviderFilter {
                name: "re",
                kind: ProviderType::Smtp,
            })
            .await
            .unwrap();
        assert_eq!(smtp.len(), 1);
        assert_eq!(smtp[0].id, "c");
    });
    let seen = gateway.seen();
    assert_eq!(
        seen[0].path,
        "/panmail.v1.EmailProviderService/ListEmailProviders"
    );
    assert_eq!(seen[0].body, r#"{"pageSize":50}"#);
    assert_eq!(seen[1].body, r#"{"pageSize":50,"pageToken":"NTA="}"#);
    assert_eq!(
        seen[2].body,
        r#"{"pageSize":50,"name":"re","type":"PROVIDER_TYPE_SMTP"}"#
    );
}

#[test]
fn a_page_token_handed_out_twice_is_an_error() {
    let gateway = Gateway::start(|_, _| ok(r#"{"providers":[],"nextPageToken":"MA=="}"#));
    run(async {
        let client = client(&gateway);
        let error = client
            .list_providers(&ProviderFilter::default())
            .await
            .unwrap_err();
        assert!(matches!(error, Error::InvalidResponse(_)), "{error:?}");
    });
    assert_eq!(gateway.seen().len(), 2);

    // A listing refusal is not read as a send's.
    let gateway = Gateway::start(|_, _| {
        refusal(
            403,
            "permission_denied",
            r#"api key is missing the \"providers:read\" scope"#,
            "",
        )
    });
    run(async {
        let client = client(&gateway);
        let error = client
            .list_providers(&ProviderFilter::default())
            .await
            .unwrap_err();
        assert!(matches!(error, Error::Auth(ref a) if a.message.contains("providers:read")));
    });
}

#[test]
fn suppressions() {
    let gateway = Gateway::start(|seen, _| match seen.path.as_str() {
        "/panmail.v1.SuppressionService/CheckSuppression" if seen.body.contains("gone") => {
            ok(r#"{"isSuppressed":true,"reason":"hard bounce"}"#)
        }
        "/panmail.v1.SuppressionService/CheckSuppression" => ok("{}"),
        "/panmail.v1.SuppressionService/RemoveSuppression" => ok("{}"),
        _ => refusal(404, "not_found", "", ""),
    });
    run(async {
        let client = client(&gateway);
        let gone = client.check_suppression("gone@example.org").await.unwrap();
        assert!(gone.suppressed);
        assert_eq!(gone.reason, "hard bounce");
        let fine = client.check_suppression("fine@example.org").await.unwrap();
        assert!(!fine.suppressed && fine.reason.is_empty());
        client.remove_suppression("gone@example.org").await.unwrap();
    });
    let seen = gateway.seen();
    assert_eq!(seen[0].body, r#"{"email":"gone@example.org"}"#);
    assert_eq!(
        seen[2].path,
        "/panmail.v1.SuppressionService/RemoveSuppression"
    );
}

#[test]
fn readiness() {
    let gateway = Gateway::start(|seen, n| {
        assert_eq!(seen.path, "/readyz");
        assert_eq!(seen.header("x-api-key"), None, "readiness takes no key");
        match n {
            0 => ok(r#"{"status":"ready"}"#),
            1 => json(
                503,
                r#"{"status":"degraded","failed":["database","outbox"]}"#,
                "",
            ),
            2 => ok("<html>a proxy's page</html>"),
            3 => json(404, "404 page not found", ""),
            _ => json(503, r#"{"code":"unavailable","message":"draining"}"#, ""),
        }
    });
    run(async {
        let client = client(&gateway);
        client.ready().await.unwrap();
        match client.ready().await {
            Err(Error::NotReady { state, failed }) => {
                assert_eq!(state, "degraded");
                assert_eq!(failed, ["database", "outbox"]);
            }
            other => panic!("{other:?}"),
        }
        assert!(matches!(
            client.ready().await,
            Err(Error::InvalidResponse(_))
        ));
        assert!(matches!(client.ready().await, Err(Error::Api(ref a)) if a.status == 404));
        assert!(
            matches!(client.ready().await, Err(Error::Api(ref a)) if a.code == Code::Unavailable)
        );
    });
}

#[test]
fn chunked_answers_are_read() {
    let gateway = Gateway::start(|_, _| {
        let half = SENT.len() / 2;
        Reply::Bytes(
            format!(
                "HTTP/1.1 200 OK\r\ntransfer-encoding: chunked\r\n\r\n{:x}\r\n{}\r\n{:x}\r\n{}\r\n0\r\n\r\n",
                half,
                &SENT[..half],
                SENT.len() - half,
                &SENT[half..]
            )
            .into_bytes(),
        )
    });
    run(async {
        let client = client(&gateway);
        for _ in 0..3 {
            let r = client.send(&message()).await.unwrap();
            assert_eq!(r.status(), Status::Pending);
        }
    });
    assert_eq!(gateway.connections(), 1);
}
