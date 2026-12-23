//! The mail to send, and how it is checked and written to the wire.

use crate::json::{self, Object, Value};
use crate::Error;

/// The mail to send. Every field borrows, so building one costs nothing;
/// start from `Message::default()` and set what you need.
///
/// ```
/// let message = panmail::Message {
///     provider_id: "3f1c2b7a-0000-4000-8000-000000000001",
///     from: "noreply@example.com",
///     to: &["someone@example.org"],
///     subject: "Your receipt",
///     text: "Thanks for your order.",
///     idempotency_key: "order-1042/receipt",
///     ..panmail::Message::default()
/// };
/// assert!(message.validate().is_ok());
/// ```
///
/// Either a body (`html`, `text`, or both) or a `template_id` is required.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Message<'a> {
    /// The configured sending provider, as shown on the Email Providers
    /// page. Required: the gateway will not guess which provider a message
    /// goes out through, because the wrong guess is mail from the wrong
    /// domain.
    pub provider_id: &'a str,
    /// Must be an address the provider is authorised to send as.
    pub from: &'a str,
    /// Recipients; at least one across `to`, `cc` and `bcc`.
    pub to: &'a [&'a str],
    /// Copied recipients.
    pub cc: &'a [&'a str],
    /// Blind recipients.
    pub bcc: &'a [&'a str],
    /// The subject. With a template, set it to override the template's.
    pub subject: &'a str,
    /// The HTML body. Send a text body too when you can: it is what
    /// recipients with images off, screen readers and spam filters read.
    pub html: &'a str,
    /// The text body.
    pub text: &'a str,
    /// Renders a stored template with `template_data` instead of the bodies.
    pub template_id: &'a str,
    /// The template's data: a JSON object, as text (`{"name":"Ada"}`).
    /// It travels as a `google.protobuf.Struct`, which is JSON and nothing
    /// more; it is checked to be an object before anything is sent.
    pub template_data: &'a str,
    /// Files to attach.
    pub attachments: &'a [Attachment<'a>],
    /// Where replies go, when not `from`.
    pub reply_to: &'a str,
    /// The Message-ID being answered, angle brackets included:
    /// `<id@example.com>`.
    pub in_reply_to: &'a str,
    /// The conversation's Message-IDs, oldest first; at most 100.
    pub references: &'a [&'a str],
    /// Asks for a read receipt at this address (`Disposition-Notification-To`);
    /// the recipient's client decides whether to send one.
    pub read_receipt_to: &'a str,
    /// Files a copy in the sender's Sent folder, as the tenant's Sent copies
    /// setting says; ignored when that is off.
    pub save_sent_copy: bool,
    /// Makes a repeated send safe. The gateway remembers the key for 24
    /// hours with the message it accepted, and answers the same key and
    /// request with that message instead of queueing another. Name what is
    /// being sent, not the attempt: an order id and the kind of mail. At
    /// most 255 printable ASCII characters. A gateway older than the key
    /// ignores it, so it promises nothing against one.
    pub idempotency_key: &'a str,
}

/// A file sent with a message.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Attachment<'a> {
    /// The name the recipient sees. Required.
    pub filename: &'a str,
    /// The content type. Empty is guessed from the filename's extension,
    /// falling back to `application/octet-stream`.
    pub content_type: &'a str,
    /// The raw bytes, not base64: the client encodes them.
    pub content: &'a [u8],
    /// Makes it an inline part the HTML refers to as `cid:<content_id>`,
    /// without the angle brackets. Empty is an ordinary attachment.
    pub content_id: &'a str,
}

/// The gateway's bound on an idempotency key, a Message-ID and a
/// Content-ID, in bytes.
const MAX_ID: usize = 255;
/// The gateway's bound on references.
const MAX_REFERENCES: usize = 100;

fn invalid(why: impl Into<String>) -> Error {
    Error::InvalidMessage(why.into())
}

impl Message<'_> {
    /// Check the message the way the gateway will, so an obvious mistake
    /// costs a clear error rather than a round trip.
    ///
    /// # Errors
    /// [`Error::InvalidMessage`], saying what is wrong.
    pub fn validate(&self) -> Result<(), Error> {
        if self.provider_id.is_empty() {
            return Err(invalid("provider id is required"));
        }
        if self.from.is_empty() {
            return Err(invalid("from address is required"));
        }
        if self.to.len() + self.cc.len() + self.bcc.len() == 0 {
            return Err(invalid("at least one recipient is required"));
        }
        if self.html.is_empty() && self.text.is_empty() && self.template_id.is_empty() {
            return Err(invalid(
                "a message needs an html body, a text body or a template id",
            ));
        }
        validate_idempotency_key(self.idempotency_key)?;
        if !self.in_reply_to.is_empty() {
            validate_message_id(self.in_reply_to)
                .map_err(|why| invalid(format!("in-reply-to: {why}")))?;
        }
        if self.references.len() > MAX_REFERENCES {
            return Err(invalid(format!(
                "{} references; the limit is {MAX_REFERENCES}",
                self.references.len()
            )));
        }
        for id in self.references {
            validate_message_id(id).map_err(|why| invalid(format!("references: {why}")))?;
        }
        if !self.template_data.is_empty() {
            match json::validate(self.template_data.as_bytes()) {
                Ok(Value::Object(_)) => {}
                Ok(_) => return Err(invalid("template data must be a JSON object")),
                Err(why) => {
                    return Err(invalid(format!(
                        "template data is not valid JSON: {}",
                        why.0
                    )))
                }
            }
        }
        for attachment in self.attachments {
            if attachment.filename.is_empty() {
                return Err(invalid("every attachment needs a filename"));
            }
            validate_content_id(attachment.content_id)
                .map_err(|why| invalid(format!("attachment {:?}: {why}", attachment.filename)))?;
        }
        Ok(())
    }

    /// Append the message as the JSON body of `SendEmail`, by the proto's
    /// JSON (camelCase) names. Assumes [`Message::validate`] passed.
    pub(crate) fn encode(&self, out: &mut Vec<u8>) {
        let mut o = Object::new(out);
        o.str("providerId", self.provider_id);
        o.str("from", self.from);
        o.strs_nonempty("to", self.to);
        o.strs_nonempty("cc", self.cc);
        o.strs_nonempty("bcc", self.bcc);
        o.str_nonempty("subject", self.subject);
        o.str_nonempty("bodyHtml", self.html);
        o.str_nonempty("bodyText", self.text);
        o.str_nonempty("templateId", self.template_id);
        if !self.template_data.is_empty() {
            o.raw("templateData", self.template_data.as_bytes());
        }
        if !self.attachments.is_empty() {
            let out = o.key("attachments");
            out.push(b'[');
            for (i, a) in self.attachments.iter().enumerate() {
                if i > 0 {
                    out.push(b',');
                }
                let mut item = Object::new(out);
                item.str("filename", a.filename);
                item.str("contentType", a.content_type_or_guess());
                if !a.content.is_empty() {
                    let out = item.key("content");
                    out.push(b'"');
                    crate::base64::encode(a.content, out);
                    out.push(b'"');
                }
                item.str_nonempty("contentId", a.content_id);
                item.finish();
            }
            out.push(b']');
        }
        o.str_nonempty("replyTo", self.reply_to);
        o.str_nonempty("inReplyTo", self.in_reply_to);
        o.strs_nonempty("references", self.references);
        o.str_nonempty("dispositionNotificationTo", self.read_receipt_to);
        o.true_or_omit("saveSentCopy", self.save_sent_copy);
        // In the body, never as the Idempotency-Key header: the field is
        // what every SDK sends, and sending both, different, is refused.
        o.str_nonempty("idempotencyKey", self.idempotency_key);
        o.finish();
    }
}

impl<'a> Attachment<'a> {
    /// The content type sent: the one given, or the one guessed from the
    /// extension (the table in `testdata/content-types.json`, which every
    /// client in this repository reads).
    #[must_use]
    pub fn content_type_or_guess(&self) -> &'a str {
        if !self.content_type.is_empty() {
            return self.content_type;
        }
        let extension = match self.filename.rsplit_once('.') {
            Some((_, ext)) if !ext.contains(['/', '\\']) => ext,
            _ => "",
        };
        CONTENT_TYPES
            .iter()
            .find(|(ext, _)| ext.eq_ignore_ascii_case(extension))
            .map_or("application/octet-stream", |(_, ty)| ty)
    }
}

/// Guessed content types, by extension.
const CONTENT_TYPES: &[(&str, &str)] = &[
    ("pdf", "application/pdf"),
    ("csv", "text/csv; charset=utf-8"),
    ("txt", "text/plain; charset=utf-8"),
    ("html", "text/html; charset=utf-8"),
    ("htm", "text/html; charset=utf-8"),
    ("json", "application/json"),
    ("png", "image/png"),
    ("jpg", "image/jpeg"),
    ("jpeg", "image/jpeg"),
    ("gif", "image/gif"),
    ("svg", "image/svg+xml"),
    ("zip", "application/zip"),
    ("ics", "text/calendar; charset=utf-8"),
];

/// The gateway's rule for a key: at most 255 printable ASCII characters.
pub(crate) fn validate_idempotency_key(key: &str) -> Result<(), Error> {
    if key.len() > MAX_ID {
        return Err(invalid(format!(
            "the idempotency key is {} characters long; the limit is {MAX_ID}",
            key.len()
        )));
    }
    if let Some(at) = key.bytes().position(|c| !(0x20..=0x7e).contains(&c)) {
        return Err(invalid(format!(
            "the idempotency key may contain only printable ASCII; byte {at} is not"
        )));
    }
    Ok(())
}

/// RFC 5322's msg-id, `<left@right>` in printable ASCII without spaces.
fn validate_message_id(id: &str) -> Result<(), String> {
    if id.len() > MAX_ID {
        return Err(format!(
            "the Message-ID is {} characters long; the limit is {MAX_ID}",
            id.len()
        ));
    }
    let inner = id
        .strip_prefix('<')
        .and_then(|rest| rest.strip_suffix('>'))
        .filter(|inner| inner.len() >= 3)
        .ok_or_else(|| {
            format!("the Message-ID {id:?} must be in angle brackets, like <id@example.com>")
        })?;
    if inner
        .bytes()
        .any(|c| c <= b' ' || c > b'~' || c == b'<' || c == b'>')
    {
        return Err(format!(
            "the Message-ID {id:?} may contain only printable ASCII without spaces"
        ));
    }
    match inner.find('@') {
        Some(at) if at > 0 && at < inner.len() - 1 => Ok(()),
        _ => Err(format!(
            "the Message-ID {id:?} must have the form <left@right>"
        )),
    }
}

/// An inline attachment's Content-ID: one token, no angle brackets.
fn validate_content_id(id: &str) -> Result<(), String> {
    if id.len() > MAX_ID {
        return Err(format!(
            "content id is {} characters long; the limit is {MAX_ID}",
            id.len()
        ));
    }
    if id
        .bytes()
        .any(|c| c <= b' ' || c > b'~' || c == b'<' || c == b'>')
    {
        return Err(
            "content id may contain only printable ASCII without spaces or angle brackets".into(),
        );
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    #![allow(clippy::unwrap_used, clippy::panic, clippy::indexing_slicing)]

    use super::*;

    fn minimal() -> Message<'static> {
        Message {
            provider_id: "p",
            from: "a@example.com",
            to: &["b@example.org"],
            text: "hi",
            ..Message::default()
        }
    }

    fn encoded(m: &Message<'_>) -> String {
        let mut out = Vec::new();
        m.encode(&mut out);
        String::from_utf8(out).unwrap()
    }

    #[test]
    fn a_minimal_message_leaves_empty_fields_out() {
        assert_eq!(
            encoded(&minimal()),
            r#"{"providerId":"p","from":"a@example.com","to":["b@example.org"],"bodyText":"hi"}"#
        );
    }

    #[test]
    fn every_field_by_its_proto_json_name() {
        let m = Message {
            provider_id: "p",
            from: "Ada <a@example.com>",
            to: &["b@example.org", "c@example.org"],
            cc: &["d@example.org"],
            bcc: &["e@example.org"],
            subject: "Hello \"you\"",
            html: "<p>hi</p>",
            text: "hi\n",
            template_id: "t",
            template_data: r#"{"name":"Ada","n":[1,2]}"#,
            attachments: &[
                Attachment {
                    filename: "a.PDF",
                    content: b"%PDF",
                    ..Attachment::default()
                },
                Attachment {
                    filename: "logo",
                    content_type: "image/png",
                    content: b"",
                    content_id: "logo@x",
                },
            ],
            reply_to: "r@example.com",
            in_reply_to: "<1@x>",
            references: &["<0@x>", "<1@x>"],
            read_receipt_to: "rr@example.com",
            save_sent_copy: true,
            idempotency_key: "order-1/receipt",
        };
        m.validate().unwrap();
        assert_eq!(
            encoded(&m),
            concat!(
                r#"{"providerId":"p","from":"Ada <a@example.com>","to":["b@example.org","c@example.org"],"#,
                r#""cc":["d@example.org"],"bcc":["e@example.org"],"subject":"Hello \"you\"","#,
                r#""bodyHtml":"<p>hi</p>","bodyText":"hi\n","templateId":"t","#,
                r#""templateData":{"name":"Ada","n":[1,2]},"#,
                r#""attachments":[{"filename":"a.PDF","contentType":"application/pdf","content":"JVBERg=="},"#,
                r#"{"filename":"logo","contentType":"image/png","contentId":"logo@x"}],"#,
                r#""replyTo":"r@example.com","inReplyTo":"<1@x>","references":["<0@x>","<1@x>"],"#,
                r#""dispositionNotificationTo":"rr@example.com","saveSentCopy":true,"#,
                r#""idempotencyKey":"order-1/receipt"}"#
            )
        );
        assert!(json::validate(encoded(&m).as_bytes()).is_ok());
    }

    #[test]
    fn refused_before_sending() {
        const NAMELESS: &[Attachment<'static>] = &[Attachment {
            filename: "",
            content_type: "",
            content: b"",
            content_id: "",
        }];
        const BRACKETED: &[Attachment<'static>] = &[Attachment {
            filename: "a",
            content_type: "",
            content: b"",
            content_id: "<x>",
        }];
        let cases: Vec<(Message<'static>, &str)> = vec![
            (
                Message {
                    provider_id: "",
                    ..minimal()
                },
                "provider id",
            ),
            (
                Message {
                    from: "",
                    ..minimal()
                },
                "from address",
            ),
            (
                Message {
                    to: &[],
                    ..minimal()
                },
                "recipient",
            ),
            (
                Message {
                    text: "",
                    ..minimal()
                },
                "html body",
            ),
            (
                Message {
                    idempotency_key: "tab\there",
                    ..minimal()
                },
                "printable ASCII",
            ),
            (
                Message {
                    in_reply_to: "no-brackets@x",
                    ..minimal()
                },
                "angle brackets",
            ),
            (
                Message {
                    in_reply_to: "<no-at>",
                    ..minimal()
                },
                "<left@right>",
            ),
            (
                Message {
                    references: &["<a b@x>"],
                    ..minimal()
                },
                "without spaces",
            ),
            (
                Message {
                    template_data: "[1]",
                    ..minimal()
                },
                "JSON object",
            ),
            (
                Message {
                    template_data: "{",
                    ..minimal()
                },
                "not valid JSON",
            ),
            (
                Message {
                    attachments: NAMELESS,
                    ..minimal()
                },
                "filename",
            ),
            (
                Message {
                    attachments: BRACKETED,
                    ..minimal()
                },
                "angle brackets",
            ),
        ];
        for (message, why) in cases {
            match message.validate() {
                Err(Error::InvalidMessage(text)) => assert!(text.contains(why), "{text}"),
                other => panic!("{why}: {other:?}"),
            }
        }
        let long = "k".repeat(256);
        let m = Message {
            idempotency_key: &long,
            ..minimal()
        };
        assert!(m.validate().is_err());
        let refs = ["<a@b>"; 101];
        let m = Message {
            references: &refs,
            ..minimal()
        };
        assert!(m.validate().is_err());
        // A template alone is a body.
        let m = Message {
            text: "",
            template_id: "t",
            ..minimal()
        };
        assert!(m.validate().is_ok());
    }

    #[test]
    fn content_types_match_the_fixture() {
        let mut checked = 0;
        json::object(
            include_bytes!("../../testdata/content-types.json"),
            |key, value| {
                if !key.is("types") {
                    return Ok(());
                }
                let Value::Object(types) = value else {
                    panic!()
                };
                json::object(types, |ext, ty| {
                    let Value::Str(ty) = ty else { panic!() };
                    let name = format!("file.{}", ext.text());
                    let a = Attachment {
                        filename: &name,
                        ..Attachment::default()
                    };
                    assert_eq!(a.content_type_or_guess(), ty.text(), "{name}");
                    checked += 1;
                    Ok(())
                })
            },
        )
        .unwrap();
        assert_eq!(checked, CONTENT_TYPES.len());
        let a = Attachment {
            filename: "README",
            ..Attachment::default()
        };
        assert_eq!(a.content_type_or_guess(), "application/octet-stream");
        let a = Attachment {
            filename: "dir.d/file",
            ..Attachment::default()
        };
        assert_eq!(a.content_type_or_guess(), "application/octet-stream");
    }
}
