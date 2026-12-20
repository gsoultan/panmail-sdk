//! A fake gateway: a plain HTTP/1.1 server on threads of its own, which
//! records each request and answers from a script.

#![allow(
    dead_code,
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::indexing_slicing
)]

use std::future::Future;
use std::io::{Read, Write};
use std::net::{SocketAddr, TcpListener, TcpStream};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::mpsc::{channel, Receiver, Sender};
use std::sync::Arc;
use std::time::Duration;

/// Run `future` on a fresh single-core runtime.
pub fn run<F: Future>(future: F) -> F::Output {
    kinetio::Runtime::new().unwrap().block_on(future)
}

/// A request as the gateway saw it.
#[derive(Clone, Debug)]
pub struct Seen {
    pub method: String,
    pub path: String,
    pub headers: Vec<(String, String)>,
    pub body: String,
    /// Which connection it came on, counting from 0.
    pub connection: usize,
}

impl Seen {
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers
            .iter()
            .find(|(n, _)| n.eq_ignore_ascii_case(name))
            .map(|(_, v)| v.as_str())
    }
}

/// What the gateway does with a request.
pub enum Reply {
    /// Write these bytes and keep the connection.
    Bytes(Vec<u8>),
    /// Write these bytes and close the connection.
    BytesThenClose(Vec<u8>),
    /// Close the connection without answering.
    Close,
    /// Never answer.
    Silent,
}

/// `status` with a JSON body and any extra header lines.
pub fn json(status: u16, body: &str, extra: &str) -> Reply {
    Reply::Bytes(
        format!(
            "HTTP/1.1 {status} X\r\ncontent-type: application/json\r\n{extra}content-length: {}\r\n\r\n{body}",
            body.len()
        )
        .into_bytes(),
    )
}

pub fn ok(body: &str) -> Reply {
    json(200, body, "")
}

pub fn refusal(status: u16, code: &str, message: &str, extra: &str) -> Reply {
    json(
        status,
        &format!(r#"{{"code":"{code}","message":"{message}"}}"#),
        extra,
    )
}

pub const SENT: &str =
    r#"{"messageId":"0193b2f1-0000-7000-8000-000000000001","status":"EMAIL_EVENT_TYPE_PENDING"}"#;

pub struct Gateway {
    pub addr: SocketAddr,
    seen: Receiver<Seen>,
    pub connections: Arc<AtomicUsize>,
}

impl Gateway {
    /// Serve with `script`, which is given each request and how many came
    /// before it.
    pub fn start(script: impl Fn(&Seen, usize) -> Reply + Send + Sync + 'static) -> Gateway {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let (tx, rx) = channel();
        let connections = Arc::new(AtomicUsize::new(0));
        let counter = connections.clone();
        let script = Arc::new(script);
        let requests = Arc::new(AtomicUsize::new(0));
        std::thread::spawn(move || {
            for socket in listener.incoming() {
                let Ok(socket) = socket else { return };
                let n = counter.fetch_add(1, Ordering::SeqCst);
                let (tx, script, requests) = (tx.clone(), script.clone(), requests.clone());
                std::thread::spawn(move || serve(socket, n, &tx, &*script, &requests));
            }
        });
        Gateway {
            addr,
            seen: rx,
            connections,
        }
    }

    pub fn url(&self) -> String {
        format!("http://127.0.0.1:{}", self.addr.port())
    }

    /// Every request seen so far.
    pub fn seen(&self) -> Vec<Seen> {
        std::thread::sleep(Duration::from_millis(20));
        self.seen.try_iter().collect()
    }

    pub fn connections(&self) -> usize {
        self.connections.load(Ordering::SeqCst)
    }
}

fn serve(
    mut socket: TcpStream,
    connection: usize,
    tx: &Sender<Seen>,
    script: &(dyn Fn(&Seen, usize) -> Reply + Send + Sync),
    requests: &AtomicUsize,
) {
    let mut pending = Vec::new();
    let mut chunk = [0u8; 16 * 1024];
    loop {
        let Some(end) = pending.windows(4).position(|w| w == b"\r\n\r\n") else {
            match socket.read(&mut chunk) {
                Ok(0) | Err(_) => return,
                Ok(n) => {
                    pending.extend_from_slice(&chunk[..n]);
                    continue;
                }
            }
        };
        let head = String::from_utf8_lossy(&pending[..end]).into_owned();
        let mut lines = head.split("\r\n");
        let mut first = lines.next().unwrap_or("").split(' ');
        let method = first.next().unwrap_or("").to_owned();
        let path = first.next().unwrap_or("").to_owned();
        let headers: Vec<(String, String)> = lines
            .filter_map(|line| line.split_once(':'))
            .map(|(n, v)| (n.trim().to_owned(), v.trim().to_owned()))
            .collect();
        let length = headers
            .iter()
            .find(|(n, _)| n.eq_ignore_ascii_case("content-length"))
            .map_or(0, |(_, v)| v.parse::<usize>().unwrap());
        while pending.len() < end + 4 + length {
            match socket.read(&mut chunk) {
                Ok(0) | Err(_) => return,
                Ok(n) => pending.extend_from_slice(&chunk[..n]),
            }
        }
        let body = String::from_utf8_lossy(&pending[end + 4..end + 4 + length]).into_owned();
        pending.drain(..end + 4 + length);
        let seen = Seen {
            method,
            path,
            headers,
            body,
            connection,
        };
        let n = requests.fetch_add(1, Ordering::SeqCst);
        let reply = script(&seen, n);
        let _ = tx.send(seen);
        match reply {
            Reply::Bytes(bytes) => {
                if socket.write_all(&bytes).is_err() {
                    return;
                }
            }
            Reply::BytesThenClose(bytes) => {
                let _ = socket.write_all(&bytes);
                return;
            }
            Reply::Close => return,
            Reply::Silent => {
                std::thread::sleep(Duration::from_secs(5));
                return;
            }
        }
    }
}
