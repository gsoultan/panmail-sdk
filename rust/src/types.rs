//! The gateway's enums, by the names its protos give them.
//!
//! Proto3 JSON writes an enum as its name, and as a bare number when the
//! writer's descriptor has no name for it. Both are read here, so a value
//! this crate does not know yet is kept rather than failing a whole
//! response.

macro_rules! names {
    (
        $(#[$meta:meta])*
        $name:ident {
            $( $(#[$vmeta:meta])* $variant:ident = $number:literal, $wire:literal; )*
        }
    ) => {
        $(#[$meta])*
        #[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
        #[non_exhaustive]
        pub enum $name {
            $( $(#[$vmeta])* $variant, )*
            /// A value this version of the crate has no name for, by its
            /// number when the gateway sent one (or `-1` for a name).
            Other(i32),
        }

        impl $name {
            /// Every value with a name, in the proto's order.
            pub const ALL: &'static [$name] = &[$( $name::$variant, )*];

            /// The name the gateway sends, verbatim. [`Self::Other`] has
            /// none and gives `""`.
            #[must_use]
            pub const fn as_str(self) -> &'static str {
                match self {
                    $( $name::$variant => $wire, )*
                    $name::Other(_) => "",
                }
            }

            /// The value of a name the gateway sent.
            #[must_use]
            pub fn from_name(name: &str) -> Self {
                match name {
                    $( $wire => $name::$variant, )*
                    _ => $name::Other(-1),
                }
            }

            /// The value of a number the gateway sent.
            #[must_use]
            pub const fn from_number(number: i32) -> Self {
                match number {
                    $( $number => $name::$variant, )*
                    other => $name::Other(other),
                }
            }

            /// The proto number, or the one [`Self::Other`] carries.
            #[must_use]
            pub const fn number(self) -> i32 {
                match self {
                    $( $name::$variant => $number, )*
                    $name::Other(n) => n,
                }
            }
        }

        impl std::fmt::Display for $name {
            fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                match self {
                    $name::Other(n) => write!(f, "{}({n})", stringify!($name)),
                    known => f.write_str(known.as_str()),
                }
            }
        }

        impl crate::types::FromJson for $name {
            fn from_json(value: crate::json::Value<'_>) -> Option<Self> {
                match value {
                    crate::json::Value::Str(s) => Some(match s.borrowed() {
                        Some(name) => $name::from_name(name),
                        None => $name::from_name(&s.text()),
                    }),
                    crate::json::Value::Num(n) => {
                        let n = i32::try_from(n.as_i64()?).ok()?;
                        Some($name::from_number(n))
                    }
                    // Proto3 JSON leaves the zero value out; null is the
                    // same thing said aloud.
                    crate::json::Value::Null => Some($name::from_number(0)),
                    _ => None,
                }
            }
        }
    };
}

#[allow(clippy::derivable_impls)] // The variant is made by a macro.
impl Default for ProviderType {
    fn default() -> Self {
        ProviderType::Unspecified
    }
}

/// Read one of the enums above from a JSON value.
pub(crate) trait FromJson: Sized {
    fn from_json(value: crate::json::Value<'_>) -> Option<Self>;
}

names! {
    /// The state a message is in: `EmailEventType` in `event.proto`.
    ///
    /// A successful [`send`](crate::Client::send) reports
    /// [`Status::Pending`]: the gateway has the message on disk. It does
    /// not promise delivery. A filter rule can hold a message for review,
    /// and the gateway answers that with the same status and nothing else
    /// to tell them apart; subscribe to [`TriggerEvent::MailHeld`] if that
    /// matters. The rest are reported afterwards, through events and
    /// webhooks.
    Status {
        /// Proto3's zero value, not a state a message is ever in.
        Unspecified = 0, "EMAIL_EVENT_TYPE_UNSPECIFIED";
        /// Handed to the provider.
        Sent = 1, "EMAIL_EVENT_TYPE_SENT";
        /// The provider reports delivery.
        Delivered = 2, "EMAIL_EVENT_TYPE_DELIVERED";
        /// Opened, as far as a tracking pixel can tell.
        Opened = 3, "EMAIL_EVENT_TYPE_OPENED";
        /// A tracked link was followed.
        Clicked = 4, "EMAIL_EVENT_TYPE_CLICKED";
        /// Refused by the receiving side, kind unknown.
        Bounced = 5, "EMAIL_EVENT_TYPE_BOUNCED";
        /// An address that will never accept mail; suppress it.
        HardBounce = 6, "EMAIL_EVENT_TYPE_HARD_BOUNCE";
        /// A full mailbox or a server that was down.
        SoftBounce = 7, "EMAIL_EVENT_TYPE_SOFT_BOUNCE";
        /// Reported as spam.
        SpamReport = 8, "EMAIL_EVENT_TYPE_SPAM_REPORT";
        /// The recipient unsubscribed.
        Unsubscribed = 9, "EMAIL_EVENT_TYPE_UNSUBSCRIBED";
        /// Dropped by the provider before sending.
        Dropped = 10, "EMAIL_EVENT_TYPE_DROPPED";
        /// Refused by the provider.
        Rejected = 11, "EMAIL_EVENT_TYPE_REJECTED";
        /// Accepted by the gateway, on disk, not yet delivered.
        Pending = 12, "EMAIL_EVENT_TYPE_PENDING";
        /// Delivery postponed; the provider will try again.
        Deferred = 13, "EMAIL_EVENT_TYPE_DEFERRED";
        /// A complaint through a feedback loop.
        Complained = 14, "EMAIL_EVENT_TYPE_COMPLAINED";
    }
}

names! {
    /// What kind of provider a message goes out through: `ProviderType`
    /// in `provider_type.proto`. Numbers 2 to 5 are reserved there because
    /// old rows may still carry them; they come back as
    /// [`ProviderType::Other`].
    ProviderType {
        /// No type, or no filter.
        Unspecified = 0, "PROVIDER_TYPE_UNSPECIFIED";
        /// An SMTP relay.
        Smtp = 1, "PROVIDER_TYPE_SMTP";
        /// A mailbox inbound mail is read from; never chosen to send.
        Imap = 6, "PROVIDER_TYPE_IMAP";
        /// A mailbox inbound mail is read from; never chosen to send.
        Pop3 = 7, "PROVIDER_TYPE_POP3";
        /// SendGrid.
        SendGrid = 8, "PROVIDER_TYPE_SENDGRID";
        /// Amazon SES.
        Ses = 9, "PROVIDER_TYPE_SES";
        /// Postmark.
        Postmark = 10, "PROVIDER_TYPE_POSTMARK";
        /// Mailgun.
        Mailgun = 11, "PROVIDER_TYPE_MAILGUN";
    }
}

names! {
    /// What a webhook delivery is about: `WebhookTriggerEvent` in
    /// `webhook.proto`, sent verbatim in the `X-Panmail-Event` header and
    /// the envelope's `event`. Never a dotted name like `mail.bounced`.
    TriggerEvent {
        /// Proto3's zero value.
        Unspecified = 0, "WEBHOOK_TRIGGER_EVENT_UNSPECIFIED";
        /// Handed to the provider.
        MailSent = 1, "WEBHOOK_TRIGGER_EVENT_MAIL_SENT";
        /// Delivered.
        MailDelivered = 2, "WEBHOOK_TRIGGER_EVENT_MAIL_DELIVERED";
        /// Opened.
        MailOpened = 3, "WEBHOOK_TRIGGER_EVENT_MAIL_OPENED";
        /// A link was followed.
        MailClicked = 4, "WEBHOOK_TRIGGER_EVENT_MAIL_CLICKED";
        /// Bounced: `BOUNCED`, `HARD_BOUNCE` or `SOFT_BOUNCE`.
        MailBounced = 5, "WEBHOOK_TRIGGER_EVENT_MAIL_BOUNCED";
        /// A provider refused it: `REJECTED` or `DROPPED`.
        MailRejected = 6, "WEBHOOK_TRIGGER_EVENT_MAIL_REJECTED";
        /// Inbound mail arrived.
        MailInbound = 7, "WEBHOOK_TRIGGER_EVENT_MAIL_INBOUND";
        /// A filter rule held a message for review.
        MailHeld = 8, "WEBHOOK_TRIGGER_EVENT_MAIL_HELD";
        /// A person released a held message.
        MailReleased = 9, "WEBHOOK_TRIGGER_EVENT_MAIL_RELEASED";
        /// A person rejected a held message (not a provider's rejection).
        MailQuarantineRejected = 10, "WEBHOOK_TRIGGER_EVENT_MAIL_QUARANTINE_REJECTED";
        /// A held message nobody reviewed in time.
        MailExpired = 11, "WEBHOOK_TRIGGER_EVENT_MAIL_EXPIRED";
        /// FCM accepted a push.
        PushAccepted = 12, "WEBHOOK_TRIGGER_EVENT_PUSH_ACCEPTED";
        /// In the enum, never sent.
        PushDelivered = 13, "WEBHOOK_TRIGGER_EVENT_PUSH_DELIVERED";
        /// A push will be tried again.
        PushRetrying = 14, "WEBHOOK_TRIGGER_EVENT_PUSH_RETRYING";
        /// A push failed.
        PushFailed = 15, "WEBHOOK_TRIGGER_EVENT_PUSH_FAILED";
        /// A device token is dead; delete it.
        PushTokenInvalid = 16, "WEBHOOK_TRIGGER_EVENT_PUSH_TOKEN_INVALID";
        /// A provider's credentials keep failing.
        ProviderUnhealthy = 17, "WEBHOOK_TRIGGER_EVENT_PROVIDER_UNHEALTHY";
        /// A provider works again.
        ProviderRecovered = 18, "WEBHOOK_TRIGGER_EVENT_PROVIDER_RECOVERED";
        /// A WhatsApp send was accepted.
        WhatsAppAccepted = 19, "WEBHOOK_TRIGGER_EVENT_WHATSAPP_ACCEPTED";
        /// A WhatsApp send failed.
        WhatsAppFailed = 20, "WEBHOOK_TRIGGER_EVENT_WHATSAPP_FAILED";
        /// A WhatsApp message's status moved.
        WhatsAppStatus = 21, "WEBHOOK_TRIGGER_EVENT_WHATSAPP_STATUS";
        /// A customer wrote in on WhatsApp.
        WhatsAppMessageReceived = 22, "WEBHOOK_TRIGGER_EVENT_WHATSAPP_MESSAGE_RECEIVED";
        /// WhatsApp reviewed a template.
        WhatsAppTemplateStatus = 23, "WEBHOOK_TRIGGER_EVENT_WHATSAPP_TEMPLATE_STATUS";
        /// A Telegram send reached a chat.
        TelegramSent = 24, "WEBHOOK_TRIGGER_EVENT_TELEGRAM_SENT";
        /// A Telegram send failed for a chat.
        TelegramFailed = 25, "WEBHOOK_TRIGGER_EVENT_TELEGRAM_FAILED";
        /// Someone wrote to a bot, edited a message or pressed a button.
        TelegramMessageReceived = 26, "WEBHOOK_TRIGGER_EVENT_TELEGRAM_MESSAGE_RECEIVED";
        /// The bot's standing in a chat changed.
        TelegramChatStatus = 27, "WEBHOOK_TRIGGER_EVENT_TELEGRAM_CHAT_STATUS";
    }
}

#[cfg(test)]
mod tests {
    #![allow(clippy::unwrap_used, clippy::indexing_slicing, clippy::panic)]

    use super::*;
    use crate::json::{object, Value};

    /// The `constants` (and `numbers`) of a fixture in `testdata/`.
    fn fixture(json: &str) -> (Vec<String>, Vec<(i32, String)>) {
        let mut names = Vec::new();
        let mut numbers = Vec::new();
        object(json.as_bytes(), |key, value| {
            let Value::Object(members) = value else {
                return Ok(());
            };
            object(members, |k, v| {
                let Value::Str(s) = v else { panic!() };
                if key.is("constants") {
                    names.push(s.text().into_owned());
                } else if key.is("numbers") {
                    numbers.push((k.text().parse().unwrap(), s.text().into_owned()));
                }
                Ok(())
            })
        })
        .unwrap();
        (names, numbers)
    }

    fn agrees<T: Copy + PartialEq + std::fmt::Debug>(
        json: &str,
        all: &[T],
        as_str: fn(T) -> &'static str,
        from_name: fn(&str) -> T,
    ) {
        let (names, _) = fixture(json);
        let mut ours: Vec<&str> = all.iter().map(|v| as_str(*v)).collect();
        let mut theirs: Vec<&str> = names.iter().map(String::as_str).collect();
        ours.sort_unstable();
        theirs.sort_unstable();
        assert_eq!(ours, theirs);
        for name in names {
            assert_eq!(as_str(from_name(&name)), name);
        }
    }

    #[test]
    fn statuses_match_the_fixture() {
        let json = include_str!("../../testdata/event-types.json");
        agrees(json, Status::ALL, Status::as_str, Status::from_name);
        let (_, numbers) = fixture(json);
        assert_eq!(numbers.len(), Status::ALL.len());
        for (number, name) in numbers {
            assert_eq!(Status::from_number(number).as_str(), name);
            assert_eq!(Status::from_name(&name).number(), number);
        }
    }

    #[test]
    fn provider_types_match_the_fixture() {
        agrees(
            include_str!("../../testdata/provider-types.json"),
            ProviderType::ALL,
            ProviderType::as_str,
            ProviderType::from_name,
        );
        assert_eq!(ProviderType::from_number(3), ProviderType::Other(3));
    }

    #[test]
    fn trigger_events_match_the_fixture() {
        agrees(
            include_str!("../../testdata/webhook-events.json"),
            TriggerEvent::ALL,
            TriggerEvent::as_str,
            TriggerEvent::from_name,
        );
        assert_eq!(
            TriggerEvent::from_name("mail.bounced"),
            TriggerEvent::Other(-1)
        );
    }
}
