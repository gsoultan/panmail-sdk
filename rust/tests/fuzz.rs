//! Broken input, random and mutated from real bodies, through every
//! reader in the crate and through the client's HTTP path: it must come
//! back as an error, never a panic or a hang.

#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    clippy::indexing_slicing
)]

mod common;

use std::sync::Mutex;
use std::time::Duration;

use common::{run, Gateway, Reply};
use panmail::{Client, Message, ProviderFilter};

/// xorshift64*: deterministic, so a failure reproduces.
struct Rng(u64);

impl Rng {
    fn next(&mut self) -> u64 {
        self.0 ^= self.0 >> 12;
        self.0 ^= self.0 << 25;
        self.0 ^= self.0 >> 27;
        self.0.wrapping_mul(0x2545_f491_4f6c_dd1d)
    }
    fn below(&mut self, n: usize) -> usize {
        (self.next() % n.max(1) as u64) as usize
    }
}

const SEEDS: &[&[u8]] = &[
    br#"{"messageId":"0193b2f1-aa","status":"EMAIL_EVENT_TYPE_PENDING"}"#,
    br#"{"messageId":"a\u00e9\ud83d\ude00","status":12}"#,
    br#"{"code":"resource_exhausted","message":"slow down"}"#,
    br#"{"providers":[{"id":"a","name":"SES","type":"PROVIDER_TYPE_SES","allowedSenders":["*@x"]},{"id":"b","type":3}],"nextPageToken":"NTA="}"#,
    br#"{"event":"WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED","tenant_id":"t","timestamp":1,"data":{"type":6,"metadata":null}}"#,
    br#"{"status":"degraded","failed":["db"]}"#,
    br#"[1,-2.5e10,true,false,null,"x",{"a":[{}]}]"#,
];

fn mutate(rng: &mut Rng, seed: &[u8]) -> Vec<u8> {
    let mut out = seed.to_vec();
    for _ in 0..=rng.below(4) {
        match rng.below(5) {
            0 if !out.is_empty() => {
                let i = rng.below(out.len());
                out[i] = rng.next() as u8;
            }
            1 if !out.is_empty() => {
                let i = rng.below(out.len());
                out.truncate(i);
            }
            2 => {
                let i = rng.below(out.len() + 1);
                let b = b"{}[]\",:\\u0d8e-.9"[rng.below(16)];
                out.insert(i, b);
            }
            3 if out.len() > 1 => {
                let i = rng.below(out.len());
                let j = rng.below(out.len());
                out.swap(i, j);
            }
            _ => {
                let i = rng.below(out.len() + 1);
                let n = rng.below(8);
                let chunk: Vec<u8> = (0..n).map(|_| rng.next() as u8).collect();
                out.splice(i..i, chunk);
            }
        }
    }
    out
}

#[test]
fn readers_never_panic() {
    let mut rng = Rng(0x9e37_79b9_7f4a_7c15);
    for seed in SEEDS {
        panmail::__fuzz::all(seed);
    }
    for _ in 0..200_000 {
        let seed = SEEDS[rng.below(SEEDS.len())];
        panmail::__fuzz::all(&mutate(&mut rng, seed));
    }
    for _ in 0..20_000 {
        let n = rng.below(64);
        let random: Vec<u8> = (0..n).map(|_| rng.next() as u8).collect();
        panmail::__fuzz::all(&random);
    }
    // Deep nesting is refused, not recursed into.
    let deep = "[".repeat(100_000);
    panmail::__fuzz::all(deep.as_bytes());
    let deep = "{\"a\":".repeat(50_000);
    panmail::__fuzz::all(deep.as_bytes());
}

#[test]
fn broken_answers_from_the_gateway_never_panic() {
    let mut rng = Rng(42);
    let mut replies = Vec::new();
    for _ in 0..300 {
        let seed = SEEDS[rng.below(SEEDS.len())];
        let body = mutate(&mut rng, seed);
        let status = [200u16, 200, 200, 400, 409, 429, 500, 503][rng.below(8)];
        let mut reply = format!("HTTP/1.1 {status} X\r\n").into_bytes();
        match rng.below(4) {
            0 => reply
                .extend_from_slice(format!("content-length: {}\r\n\r\n", body.len()).as_bytes()),
            1 => reply.extend_from_slice(
                format!("transfer-encoding: chunked\r\n\r\n{:x}\r\n", body.len()).as_bytes(),
            ),
            2 => reply.extend_from_slice(b"retry-after: 0\r\ncontent-length: 3\r\n\r\n"),
            _ => reply.extend_from_slice(b"\r\n"),
        }
        reply.extend_from_slice(&body);
        // Sometimes break the head itself.
        if rng.below(5) == 0 {
            let reply_len = reply.len();
            reply = mutate(&mut rng, &reply[..reply_len.min(40)]);
        }
        replies.push(reply);
    }
    let count = replies.len();
    let replies = Mutex::new(replies);
    let gateway = Gateway::start(move |_, n| {
        let replies = replies.lock().unwrap();
        // Close after each, so a body without framing still ends.
        Reply::BytesThenClose(replies.get(n).cloned().unwrap_or_default())
    });
    run(async {
        let client = Client::builder(&gateway.url(), "k")
            .timeout(Duration::from_millis(500))
            .build()
            .unwrap();
        let message = Message {
            provider_id: "p",
            from: "a@example.com",
            to: &["b@example.org"],
            text: "hi",
            ..Message::default()
        };
        for i in 0..count {
            match i % 4 {
                0 => drop(client.send(&message).await),
                1 => drop(client.list_providers(&ProviderFilter::default()).await),
                2 => drop(client.check_suppression("a@example.org").await),
                _ => drop(client.ready().await),
            }
        }
    });
}
