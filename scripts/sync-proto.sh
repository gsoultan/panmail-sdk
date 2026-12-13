#!/usr/bin/env bash
# Re-copies the published protos from a panmail checkout.
#
# The published set is deliberately byte-identical to the gateway's, so drift
# is impossible to introduce by accident. Run this after the gateway's proto
# changes, and commit whatever it produces.
#
# webhook.proto is in the set because the clients verify webhook deliveries and
# expose WebhookTriggerEvent as constants. It is the vocabulary a receiver
# matches on, so it is part of this SDK's contract whether or not anything here
# generates code from it.
#
# The three provider files are ListEmailProviders' import closure. They are
# copied whole, so they bring the rest of EmailProviderService with them —
# create, update, delete — which the clients never call. Trimming them would
# end the byte-for-byte match that makes drift checkable at all.
#
# event_service.proto is ListEvents, which MessageEvents calls. The rest of
# EventService — metrics, archives — comes with it for the same reason.
# suppression_service.proto and suppression.proto are CheckSuppression and
# RemoveSuppression's closure, with add, import and list alongside.
# push.proto is SendPush, ValidatePush and GetPushMessage; the provider,
# report and dead-token procedures come with it for the same reason.
# whatsapp.proto is SendWhatsApp and GetWhatsAppMessage; providers, templates,
# the report and the inbox come with it for the same reason.
# telegram.proto is SendTelegram, GetTelegramMessage and UploadTelegramMedia;
# bots, the report and the inbox come with it for the same reason.
set -euo pipefail

gateway="${1:-}"
if [[ -z "$gateway" ]]; then
    echo "usage: $0 /path/to/panmail" >&2
    exit 2
fi

source_dir="$gateway/api/panmail/v1"
target_dir="$(dirname "$0")/../proto/panmail/v1"

if [[ ! -d "$source_dir" ]]; then
    echo "no protos at $source_dir" >&2
    exit 1
fi

for file in common.proto event.proto email_service.proto webhook.proto \
    email_provider_service.proto email_provider.proto provider_type.proto \
    event_service.proto suppression_service.proto suppression.proto push.proto whatsapp.proto telegram.proto; do
    cp "$source_dir/$file" "$target_dir/$file"
    echo "synced $file"
done
