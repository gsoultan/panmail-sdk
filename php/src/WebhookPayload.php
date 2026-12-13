<?php

declare(strict_types=1);

namespace Panmail;

/**
 * The typed data of a webhook delivery: a MailEvent, MailHeld,
 * MailHoldOutcome, InboundMail, PushEvent, PushProviderHealth, WhatsAppEvent,
 * WhatsAppInbound, WhatsAppTemplateStatus, TelegramEvent, TelegramInbound or
 * TelegramChatStatus. The delivery's event decides which.
 */
interface WebhookPayload
{
}
