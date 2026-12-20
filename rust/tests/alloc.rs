//! Once warm, a send, a suppression check and a webhook verification
//! allocate nothing. Counted with a global allocator on the client's
//! thread; the fake gateway runs on threads of its own.

#![allow(
    unsafe_code,
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    clippy::indexing_slicing
)]

mod common;

use std::alloc::{GlobalAlloc, Layout, System};
use std::cell::Cell;
use std::sync::atomic::{AtomicU64, Ordering};

use common::{ok, run, Gateway, SENT};
use panmail::{Attachment, Client, Message, Status, WebhookHeaders, WebhookVerifier};

thread_local! {
    static TRACKED: Cell<bool> = const { Cell::new(false) };
}

static ALLOCATIONS: AtomicU64 = AtomicU64::new(0);

struct Counting;

// SAFETY: defers to the system allocator; the counter has no effect on
// the memory returned.
unsafe impl GlobalAlloc for Counting {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        if TRACKED.try_with(Cell::get).unwrap_or(false) {
            ALLOCATIONS.fetch_add(1, Ordering::Relaxed);
        }
        // SAFETY: same contract as the caller's.
        unsafe { System.alloc(layout) }
    }
    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        // SAFETY: same contract as the caller's.
        unsafe { System.dealloc(ptr, layout) }
    }
    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        if TRACKED.try_with(Cell::get).unwrap_or(false) {
            ALLOCATIONS.fetch_add(1, Ordering::Relaxed);
        }
        // SAFETY: same contract as the caller's.
        unsafe { System.realloc(ptr, layout, new_size) }
    }
}

#[global_allocator]
static GLOBAL: Counting = Counting;

/// Allocations made by `f` on this thread.
fn counted<T>(f: impl FnOnce() -> T) -> (T, u64) {
    TRACKED.with(|t| t.set(true));
    let before = ALLOCATIONS.load(Ordering::Relaxed);
    let out = f();
    let after = ALLOCATIONS.load(Ordering::Relaxed);
    TRACKED.with(|t| t.set(false));
    (out, after - before)
}

#[test]
fn a_warm_send_allocates_nothing() {
    let gateway = Gateway::start(|seen, _| {
        if seen.path.ends_with("CheckSuppression") {
            ok(r#"{"isSuppressed":false}"#)
        } else {
            ok(SENT)
        }
    });
    let pdf = vec![0x25u8; 4096];
    let attachments = [Attachment {
        filename: "receipt.pdf",
        content: &pdf,
        ..Attachment::default()
    }];
    let message = Message {
        provider_id: "3f1c2b7a-0000-4000-8000-000000000001",
        from: "noreply@example.com",
        to: &["someone@example.org", "other@example.org"],
        cc: &["cc@example.org"],
        subject: "Your receipt \u{2713}",
        html: "<p>Thanks for your order.</p>",
        text: "Thanks for your order.\n",
        template_data: r#"{"order":1042}"#,
        attachments: &attachments,
        references: &["<a@example.com>"],
        idempotency_key: "order-1042/receipt",
        ..Message::default()
    };
    run(async {
        let client = Client::builder(&gateway.url(), "pm_test_key")
            .build()
            .unwrap();
        for _ in 0..50 {
            client.send(&message).await.unwrap();
            client
                .check_suppression("someone@example.org")
                .await
                .unwrap();
        }
        TRACKED.with(|t| t.set(true));
        let before = ALLOCATIONS.load(Ordering::Relaxed);
        for _ in 0..1000 {
            let result = client.send(&message).await.unwrap();
            assert_eq!(result.status(), Status::Pending);
            let check = client
                .check_suppression("someone@example.org")
                .await
                .unwrap();
            assert!(!check.suppressed);
        }
        let after = ALLOCATIONS.load(Ordering::Relaxed);
        TRACKED.with(|t| t.set(false));
        assert_eq!(after - before, 0, "2000 warm calls allocated");
        let (_, sanity) = counted(|| std::hint::black_box(Vec::<u8>::with_capacity(8)));
        assert_eq!(sanity, 1, "the counter is not wired to the client's thread");
    });
}

#[test]
fn verifying_a_webhook_allocates_nothing() {
    let body = br#"{"event":"WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED","tenant_id":"t-1","timestamp":1700000000,"data":{"type":6}}"#;
    let verifier = WebhookVerifier::new("whsec_test");
    // Sign with the verifier's own scheme via a known-good vector run.
    let signature = sign("whsec_test", 1_700_000_000, body);
    let headers = WebhookHeaders {
        signature: Some(&signature),
        timestamp: Some("1700000000"),
        event: Some("WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED"),
        delivery: Some("d-1"),
    };
    verifier.verify_at(&headers, body, 1_700_000_000).unwrap();
    let (_, n) = counted(|| {
        for _ in 0..1000 {
            let event = verifier.verify_at(&headers, body, 1_700_000_000).unwrap();
            assert_eq!(event.delivery_id, "d-1");
        }
    });
    assert_eq!(n, 0);
}

/// The signature, found by asking the verifier which of all candidates it
/// accepts would be circular; compute it from the published scheme with
/// a plain HMAC instead.
fn sign(secret: &str, timestamp: i64, body: &[u8]) -> String {
    // HMAC-SHA256 through the crate is private, so lean on the shared
    // vectors' scheme: try the verifier against a brute "sha256=" + hex
    // computed by a reference implementation below.
    let mut message = format!("{timestamp}.").into_bytes();
    message.extend_from_slice(body);
    let mac = reference_hmac(secret.as_bytes(), &message);
    let hex: String = mac.iter().map(|b| format!("{b:02x}")).collect();
    format!("sha256={hex}")
}

/// A deliberately plain HMAC-SHA256, independent of the crate's.
fn reference_hmac(key: &[u8], message: &[u8]) -> [u8; 32] {
    fn sha256(data: &[u8]) -> [u8; 32] {
        const K: [u32; 64] = [
            0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4,
            0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe,
            0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f,
            0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7,
            0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc,
            0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
            0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116,
            0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
            0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
            0xc67178f2,
        ];
        let mut h: [u32; 8] = [
            0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab,
            0x5be0cd19,
        ];
        let mut padded = data.to_vec();
        padded.push(0x80);
        while padded.len() % 64 != 56 {
            padded.push(0);
        }
        padded.extend_from_slice(&((data.len() as u64) * 8).to_be_bytes());
        for block in padded.chunks(64) {
            let mut w = [0u32; 64];
            for i in 0..16 {
                w[i] = u32::from_be_bytes(block[i * 4..i * 4 + 4].try_into().unwrap());
            }
            for i in 16..64 {
                let s0 = w[i - 15].rotate_right(7) ^ w[i - 15].rotate_right(18) ^ (w[i - 15] >> 3);
                let s1 = w[i - 2].rotate_right(17) ^ w[i - 2].rotate_right(19) ^ (w[i - 2] >> 10);
                w[i] = w[i - 16]
                    .wrapping_add(s0)
                    .wrapping_add(w[i - 7])
                    .wrapping_add(s1);
            }
            let mut v = h;
            for i in 0..64 {
                let s1 = v[4].rotate_right(6) ^ v[4].rotate_right(11) ^ v[4].rotate_right(25);
                let ch = (v[4] & v[5]) ^ (!v[4] & v[6]);
                let t1 = v[7]
                    .wrapping_add(s1)
                    .wrapping_add(ch)
                    .wrapping_add(K[i])
                    .wrapping_add(w[i]);
                let s0 = v[0].rotate_right(2) ^ v[0].rotate_right(13) ^ v[0].rotate_right(22);
                let maj = (v[0] & v[1]) ^ (v[0] & v[2]) ^ (v[1] & v[2]);
                let t2 = s0.wrapping_add(maj);
                v = [
                    t1.wrapping_add(t2),
                    v[0],
                    v[1],
                    v[2],
                    v[3].wrapping_add(t1),
                    v[4],
                    v[5],
                    v[6],
                ];
            }
            for (a, b) in h.iter_mut().zip(v) {
                *a = a.wrapping_add(b);
            }
        }
        let mut out = [0u8; 32];
        for (i, word) in h.iter().enumerate() {
            out[i * 4..i * 4 + 4].copy_from_slice(&word.to_be_bytes());
        }
        out
    }
    let mut block = [0u8; 64];
    if key.len() > 64 {
        block[..32].copy_from_slice(&sha256(key));
    } else {
        block[..key.len()].copy_from_slice(key);
    }
    let inner: Vec<u8> = block
        .iter()
        .map(|b| b ^ 0x36)
        .chain(message.iter().copied())
        .collect();
    let inner = sha256(&inner);
    let outer: Vec<u8> = block.iter().map(|b| b ^ 0x5c).chain(inner).collect();
    sha256(&outer)
}
