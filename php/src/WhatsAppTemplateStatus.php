<?php

declare(strict_types=1);

namespace Panmail;

/** The payload of TriggerEvent::WHATSAPP_TEMPLATE_STATUS: WhatsApp's review of a template. */
final class WhatsAppTemplateStatus implements WebhookPayload
{
    public function __construct(
        public readonly string $providerId,
        public readonly string $templateId,
        public readonly string $name,
        public readonly string $language,
        public readonly string $category,

        /** WhatsApp's: APPROVED, REJECTED, PENDING…. */
        public readonly string $status,
    ) {
    }
}
