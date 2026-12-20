//! Just enough JSON for the wire contract, written here so the crate has
//! no dependency for it.
//!
//! The writer appends to a buffer the caller keeps. The reader walks a
//! body in place: strings come back as slices of it and are unescaped only
//! when asked, so reading a response allocates nothing. Both are strict
//! RFC 8259, and the reader refuses anything nested deeper than
//! [`MAX_DEPTH`] rather than trusting the other side to stop.

use std::borrow::Cow;

/// How deep the reader follows arrays and objects.
pub(crate) const MAX_DEPTH: usize = 64;

/// Why a body is not the JSON expected. Kept small and static: it is
/// reported as part of an error, never shown alone.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) struct Malformed(pub(crate) &'static str);

pub(crate) type Result<T> = std::result::Result<T, Malformed>;

// ---------------------------------------------------------------- writer

const HEX: &[u8; 16] = b"0123456789abcdef";

/// Append `s` as a JSON string, quotes included.
pub(crate) fn write_str(out: &mut Vec<u8>, s: &str) {
    out.push(b'"');
    let bytes = s.as_bytes();
    let mut start = 0;
    for (i, &b) in bytes.iter().enumerate() {
        let escape: &[u8] = match b {
            b'"' => b"\\\"",
            b'\\' => b"\\\\",
            b'\n' => b"\\n",
            b'\r' => b"\\r",
            b'\t' => b"\\t",
            0x00..=0x1f => b"",
            _ => continue,
        };
        out.extend_from_slice(bytes.get(start..i).unwrap_or(&[]));
        if escape.is_empty() {
            out.extend_from_slice(b"\\u00");
            out.push(HEX.get(usize::from(b >> 4)).copied().unwrap_or(b'0'));
            out.push(HEX.get(usize::from(b & 0xf)).copied().unwrap_or(b'0'));
        } else {
            out.extend_from_slice(escape);
        }
        start = i + 1;
    }
    out.extend_from_slice(bytes.get(start..).unwrap_or(&[]));
    out.push(b'"');
}

/// Append an unsigned number.
pub(crate) fn write_u64(out: &mut Vec<u8>, mut n: u64) {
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
    out.extend_from_slice(digits.get(at..).unwrap_or(&[]));
}

/// Writes one object's members, comma separated.
pub(crate) struct Object<'o> {
    out: &'o mut Vec<u8>,
    first: bool,
}

impl<'o> Object<'o> {
    pub(crate) fn new(out: &'o mut Vec<u8>) -> Object<'o> {
        out.push(b'{');
        Object { out, first: true }
    }

    /// Start a member; the value is written next.
    pub(crate) fn key(&mut self, key: &str) -> &mut Vec<u8> {
        if !self.first {
            self.out.push(b',');
        }
        self.first = false;
        write_str(self.out, key);
        self.out.push(b':');
        self.out
    }

    /// A string member.
    pub(crate) fn str(&mut self, key: &str, value: &str) {
        let out = self.key(key);
        write_str(out, value);
    }

    /// A string member, left out when empty (proto3 JSON's zero value).
    pub(crate) fn str_nonempty(&mut self, key: &str, value: &str) {
        if !value.is_empty() {
            self.str(key, value);
        }
    }

    /// An array of strings, left out when empty.
    pub(crate) fn strs_nonempty(&mut self, key: &str, values: &[&str]) {
        if values.is_empty() {
            return;
        }
        let out = self.key(key);
        out.push(b'[');
        for (i, value) in values.iter().enumerate() {
            if i > 0 {
                out.push(b',');
            }
            write_str(out, value);
        }
        out.push(b']');
    }

    /// A number member.
    pub(crate) fn u64(&mut self, key: &str, value: u64) {
        let out = self.key(key);
        write_u64(out, value);
    }

    /// `true`, or nothing.
    pub(crate) fn true_or_omit(&mut self, key: &str, value: bool) {
        if value {
            self.key(key).extend_from_slice(b"true");
        }
    }

    /// A value already encoded as JSON, written as it is.
    pub(crate) fn raw(&mut self, key: &str, json: &[u8]) {
        self.key(key).extend_from_slice(json);
    }

    pub(crate) fn finish(self) {
        self.out.push(b'}');
    }
}

// ---------------------------------------------------------------- reader

/// A string as it appears in the body, between its quotes, escapes and
/// all. Already checked to be well formed and valid UTF-8.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) struct Str<'a> {
    raw: &'a str,
    escaped: bool,
}

impl<'a> Str<'a> {
    /// The text, borrowed when it has no escapes.
    pub(crate) fn text(self) -> Cow<'a, str> {
        if !self.escaped {
            return Cow::Borrowed(self.raw);
        }
        let mut out = Vec::with_capacity(self.raw.len());
        unescape(self.raw.as_bytes(), &mut out);
        // Unescaping valid JSON yields valid UTF-8; a lossy conversion is
        // only a guard.
        match String::from_utf8(out) {
            Ok(text) => Cow::Owned(text),
            Err(error) => Cow::Owned(String::from_utf8_lossy(error.as_bytes()).into_owned()),
        }
    }

    /// The text without allocating, when it has no escapes.
    pub(crate) fn borrowed(self) -> Option<&'a str> {
        (!self.escaped).then_some(self.raw)
    }

    /// Whether the text is `want`, without allocating.
    pub(crate) fn is(self, want: &str) -> bool {
        if !self.escaped {
            return self.raw == want;
        }
        let mut rest = want.as_bytes();
        let mut ok = true;
        for_each_unescaped(self.raw.as_bytes(), |chunk| {
            match rest.strip_prefix(chunk) {
                Some(after) if ok => rest = after,
                _ => ok = false,
            }
        });
        ok && rest.is_empty()
    }

    /// Length of the text once unescaped.
    pub(crate) fn len(self) -> usize {
        if !self.escaped {
            return self.raw.len();
        }
        let mut n = 0;
        for_each_unescaped(self.raw.as_bytes(), |chunk| n += chunk.len());
        n
    }
}

fn unescape(raw: &[u8], out: &mut Vec<u8>) {
    for_each_unescaped(raw, |chunk| out.extend_from_slice(chunk));
}

/// Hand `f` the text of an already-validated string body in pieces.
fn for_each_unescaped(raw: &[u8], mut f: impl FnMut(&[u8])) {
    let mut i = 0;
    let mut start = 0;
    while let Some(&b) = raw.get(i) {
        if b != b'\\' {
            i += 1;
            continue;
        }
        f(raw.get(start..i).unwrap_or(&[]));
        let esc = raw.get(i + 1).copied().unwrap_or(b'\\');
        i += 2;
        let single = match esc {
            b'"' => Some(b'"'),
            b'\\' => Some(b'\\'),
            b'/' => Some(b'/'),
            b'b' => Some(0x08),
            b'f' => Some(0x0c),
            b'n' => Some(b'\n'),
            b'r' => Some(b'\r'),
            b't' => Some(b'\t'),
            _ => None,
        };
        if let Some(c) = single {
            f(&[c]);
        } else {
            let mut code = u32::from(hex4(raw.get(i..i + 4)).unwrap_or(0xfffd));
            i += 4;
            if (0xd800..0xdc00).contains(&code)
                && raw.get(i) == Some(&b'\\')
                && raw.get(i + 1) == Some(&b'u')
            {
                if let Some(low) = hex4(raw.get(i + 2..i + 6)) {
                    if (0xdc00..0xe000).contains(&low) {
                        code = 0x10000 + ((code - 0xd800) << 10) + (u32::from(low) - 0xdc00);
                        i += 6;
                    }
                }
            }
            let c = char::from_u32(code).unwrap_or('\u{fffd}');
            let mut utf8 = [0u8; 4];
            f(c.encode_utf8(&mut utf8).as_bytes());
        }
        start = i;
    }
    f(raw.get(start..).unwrap_or(&[]));
}

fn hex4(digits: Option<&[u8]>) -> Option<u16> {
    let digits = digits?;
    if digits.len() != 4 {
        return None;
    }
    let mut n: u16 = 0;
    for &d in digits {
        let v = match d {
            b'0'..=b'9' => d - b'0',
            b'a'..=b'f' => d - b'a' + 10,
            b'A'..=b'F' => d - b'A' + 10,
            _ => return None,
        };
        n = (n << 4) | u16::from(v);
    }
    Some(n)
}

/// A number, as written.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) struct Num<'a>(&'a str);

impl Num<'_> {
    /// The number when it is an integer in range.
    pub(crate) fn as_i64(self) -> Option<i64> {
        self.0.parse().ok()
    }
}

/// One JSON value, with containers left unread.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum Value<'a> {
    Null,
    Bool(bool),
    Num(Num<'a>),
    Str(Str<'a>),
    /// An object or array, as the bytes it occupies.
    Object(&'a [u8]),
    Array(&'a [u8]),
}

/// A reader over one JSON text.
pub(crate) struct Reader<'a> {
    bytes: &'a [u8],
    pos: usize,
}

impl<'a> Reader<'a> {
    pub(crate) fn new(bytes: &'a [u8]) -> Reader<'a> {
        Reader { bytes, pos: 0 }
    }

    fn peek(&self) -> Option<u8> {
        self.bytes.get(self.pos).copied()
    }

    fn ws(&mut self) {
        while matches!(self.peek(), Some(b' ' | b'\t' | b'\n' | b'\r')) {
            self.pos += 1;
        }
    }

    fn expect(&mut self, b: u8, why: &'static str) -> Result<()> {
        self.ws();
        if self.peek() == Some(b) {
            self.pos += 1;
            Ok(())
        } else {
            Err(Malformed(why))
        }
    }

    /// Check that nothing but whitespace is left.
    pub(crate) fn end(&mut self) -> Result<()> {
        self.ws();
        if self.pos == self.bytes.len() {
            Ok(())
        } else {
            Err(Malformed("text after the value"))
        }
    }

    /// Read a value, validating containers in full without decoding them.
    pub(crate) fn value(&mut self) -> Result<Value<'a>> {
        self.value_at(0)
    }

    fn value_at(&mut self, depth: usize) -> Result<Value<'a>> {
        self.ws();
        let start = self.pos;
        match self.peek() {
            Some(b'"') => self.string().map(Value::Str),
            Some(b'{') | Some(b'[') => {
                let object = self.peek() == Some(b'{');
                self.skip_container(depth)?;
                let raw = self.bytes.get(start..self.pos).unwrap_or(&[]);
                Ok(if object {
                    Value::Object(raw)
                } else {
                    Value::Array(raw)
                })
            }
            Some(b't') => self.literal(b"true").map(|()| Value::Bool(true)),
            Some(b'f') => self.literal(b"false").map(|()| Value::Bool(false)),
            Some(b'n') => self.literal(b"null").map(|()| Value::Null),
            Some(b'-' | b'0'..=b'9') => self.number().map(Value::Num),
            _ => Err(Malformed("expected a value")),
        }
    }

    fn literal(&mut self, word: &'static [u8]) -> Result<()> {
        let end = self.pos + word.len();
        if self.bytes.get(self.pos..end) == Some(word) {
            self.pos = end;
            Ok(())
        } else {
            Err(Malformed("invalid literal"))
        }
    }

    fn digits(&mut self) -> usize {
        let start = self.pos;
        while matches!(self.peek(), Some(b'0'..=b'9')) {
            self.pos += 1;
        }
        self.pos - start
    }

    fn number(&mut self) -> Result<Num<'a>> {
        let start = self.pos;
        if self.peek() == Some(b'-') {
            self.pos += 1;
        }
        match self.peek() {
            Some(b'0') => self.pos += 1,
            Some(b'1'..=b'9') => {
                self.digits();
            }
            _ => return Err(Malformed("invalid number")),
        }
        if self.peek() == Some(b'.') {
            self.pos += 1;
            if self.digits() == 0 {
                return Err(Malformed("invalid number"));
            }
        }
        if matches!(self.peek(), Some(b'e' | b'E')) {
            self.pos += 1;
            if matches!(self.peek(), Some(b'+' | b'-')) {
                self.pos += 1;
            }
            if self.digits() == 0 {
                return Err(Malformed("invalid number"));
            }
        }
        let raw = self.bytes.get(start..self.pos).unwrap_or(&[]);
        // Only ASCII digits and signs were accepted.
        std::str::from_utf8(raw)
            .map(Num)
            .map_err(|_| Malformed("invalid number"))
    }

    fn string(&mut self) -> Result<Str<'a>> {
        self.expect(b'"', "expected a string")?;
        let start = self.pos;
        let mut escaped = false;
        loop {
            match self.peek() {
                None => return Err(Malformed("unterminated string")),
                Some(b'"') => break,
                Some(b'\\') => {
                    escaped = true;
                    self.pos += 1;
                    match self.peek() {
                        Some(b'"' | b'\\' | b'/' | b'b' | b'f' | b'n' | b'r' | b't') => {
                            self.pos += 1;
                        }
                        Some(b'u') => {
                            self.pos += 1;
                            if hex4(self.bytes.get(self.pos..self.pos + 4)).is_none() {
                                return Err(Malformed("invalid \\u escape"));
                            }
                            self.pos += 4;
                        }
                        _ => return Err(Malformed("invalid escape")),
                    }
                }
                Some(0x00..=0x1f) => return Err(Malformed("control character in a string")),
                Some(_) => self.pos += 1,
            }
        }
        let raw = self.bytes.get(start..self.pos).unwrap_or(&[]);
        self.pos += 1;
        let raw = std::str::from_utf8(raw).map_err(|_| Malformed("a string is not UTF-8"))?;
        Ok(Str { raw, escaped })
    }

    fn skip_container(&mut self, depth: usize) -> Result<()> {
        if depth >= MAX_DEPTH {
            return Err(Malformed("nested too deeply"));
        }
        let object = self.peek() == Some(b'{');
        self.pos += 1;
        let close = if object { b'}' } else { b']' };
        self.ws();
        if self.peek() == Some(close) {
            self.pos += 1;
            return Ok(());
        }
        loop {
            if object {
                self.ws();
                self.string()?;
                self.expect(b':', "expected ':'")?;
            }
            self.value_at(depth + 1)?;
            self.ws();
            match self.peek() {
                Some(b',') => self.pos += 1,
                Some(c) if c == close => {
                    self.pos += 1;
                    return Ok(());
                }
                _ => return Err(Malformed("expected ',' or the end of a container")),
            }
        }
    }
}

/// Visit the members of the object in `json`, which must be the whole
/// text. Members are visited in order; a repeated key is visited again.
pub(crate) fn object<'a>(
    json: &'a [u8],
    mut member: impl FnMut(Str<'a>, Value<'a>) -> Result<()>,
) -> Result<()> {
    let mut reader = Reader::new(json);
    reader.ws();
    if reader.peek() != Some(b'{') {
        return Err(Malformed("expected an object"));
    }
    reader.pos += 1;
    reader.ws();
    if reader.peek() == Some(b'}') {
        reader.pos += 1;
        return reader.end();
    }
    loop {
        reader.ws();
        let key = reader.string()?;
        reader.expect(b':', "expected ':'")?;
        let value = reader.value_at(1)?;
        member(key, value)?;
        reader.ws();
        match reader.peek() {
            Some(b',') => reader.pos += 1,
            Some(b'}') => {
                reader.pos += 1;
                return reader.end();
            }
            _ => return Err(Malformed("expected ',' or '}'")),
        }
    }
}

/// Visit the elements of the array in `json`, which must be the whole
/// text (an [`Value::Array`] as read).
pub(crate) fn array<'a>(
    json: &'a [u8],
    mut element: impl FnMut(Value<'a>) -> Result<()>,
) -> Result<()> {
    let mut reader = Reader::new(json);
    reader.ws();
    if reader.peek() != Some(b'[') {
        return Err(Malformed("expected an array"));
    }
    reader.pos += 1;
    reader.ws();
    if reader.peek() == Some(b']') {
        reader.pos += 1;
        return reader.end();
    }
    loop {
        let value = reader.value_at(1)?;
        element(value)?;
        reader.ws();
        match reader.peek() {
            Some(b',') => reader.pos += 1,
            Some(b']') => {
                reader.pos += 1;
                return reader.end();
            }
            _ => return Err(Malformed("expected ',' or ']'")),
        }
    }
}

/// Check that `json` is one well-formed JSON value and nothing else.
pub(crate) fn validate(json: &[u8]) -> Result<Value<'_>> {
    let mut reader = Reader::new(json);
    let value = reader.value()?;
    reader.end()?;
    Ok(value)
}

#[cfg(test)]
mod tests {
    #![allow(clippy::unwrap_used, clippy::indexing_slicing, clippy::panic)]

    use super::*;

    fn encoded(s: &str) -> String {
        let mut out = Vec::new();
        write_str(&mut out, s);
        String::from_utf8(out).unwrap()
    }

    #[test]
    fn writes_strings_that_read_back() {
        for s in [
            "",
            "plain",
            "quote \" and \\ backslash",
            "line\nbreak\r\ttab",
            "\u{0}\u{1f}\u{7f}",
            "héllo ✓ 😀",
            "</script>",
        ] {
            let json = encoded(s);
            let mut reader = Reader::new(json.as_bytes());
            let Value::Str(read) = reader.value().unwrap() else {
                panic!("{json}")
            };
            assert_eq!(read.text(), s, "{json}");
            assert!(read.is(s));
            assert_eq!(read.len(), s.len());
        }
        assert_eq!(encoded("a\u{1}b"), r#""a\u0001b""#);
    }

    #[test]
    fn unescapes_surrogate_pairs_and_lone_halves() {
        let Value::Str(s) = validate(br#""\ud83d\ude00 \u00e9 \/""#).unwrap() else {
            panic!()
        };
        assert_eq!(s.text(), "😀 é /");
        assert!(s.is("😀 é /"));
        assert!(!s.is("😀 é"));
        assert!(!s.is("😀 é /x"));
        let Value::Str(lone) = validate(br#""\ud83d!""#).unwrap() else {
            panic!()
        };
        assert_eq!(lone.text(), "\u{fffd}!");
    }

    #[test]
    fn numbers() {
        for (n, text) in [(0u64, "0"), (7, "7"), (u64::MAX, "18446744073709551615")] {
            let mut out = Vec::new();
            write_u64(&mut out, n);
            assert_eq!(out, text.as_bytes());
        }
        for (n, text) in [(0i64, "0"), (-1, "-1"), (i64::MAX, "9223372036854775807")] {
            let Value::Num(read) = validate(text.as_bytes()).unwrap() else {
                panic!()
            };
            assert_eq!(read.as_i64(), Some(n));
        }
        assert!(validate(b"1.5e10").is_ok());
        for bad in ["01", "-", "1.", "1e", ".5", "+1"] {
            assert!(validate(bad.as_bytes()).is_err(), "{bad}");
        }
    }

    #[test]
    fn objects_and_arrays() {
        let json = br#" { "a" : [1, "two", {"x": null}], "b": true, "c": {} , "d": [] } "#;
        let mut keys = Vec::new();
        object(json, |key, value| {
            keys.push(key.text().into_owned());
            if key.is("a") {
                let mut n = 0;
                array(
                    match value {
                        Value::Array(raw) => raw,
                        _ => panic!(),
                    },
                    |_| {
                        n += 1;
                        Ok(())
                    },
                )
                .unwrap();
                assert_eq!(n, 3);
            }
            Ok(())
        })
        .unwrap();
        assert_eq!(keys, ["a", "b", "c", "d"]);
    }

    #[test]
    fn refuses_what_is_not_json() {
        for bad in [
            "",
            "{",
            "{\"a\"}",
            "{\"a\":1,}",
            "[1,]",
            "[1 2]",
            "\"unterminated",
            "\"bad \\x escape\"",
            "\"bad \\u12 escape\"",
            "\"tab\tinside\"",
            "nul",
            "{} {}",
            "{'a':1}",
        ] {
            assert!(validate(bad.as_bytes()).is_err(), "{bad:?}");
        }
        assert!(validate(b"\"\xff\"").is_err());
        let deep = "[".repeat(MAX_DEPTH + 1) + &"]".repeat(MAX_DEPTH + 1);
        assert!(validate(deep.as_bytes()).is_err());
        let shallow = "[".repeat(MAX_DEPTH - 1) + &"]".repeat(MAX_DEPTH - 1);
        assert!(validate(shallow.as_bytes()).is_ok());
    }
}
