#!/usr/bin/env bash
# Copyright (c) Microsoft. All rights reserved.
# Licensed under the MIT license. See LICENSE.md file in the project root for full license information.

set -euo pipefail
set +x  # Never trace secrets

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
SECRETS_DIR="${BUILD_SOURCESDIRECTORY:-$REPO_ROOT}/secrets"
SUBSCRIPTIONS_FILE="$SECRETS_DIR/test.subscriptions.regions.json"

if [[ ! -f "$SUBSCRIPTIONS_FILE" ]]; then
  echo "ERROR: Subscriptions JSON not found at $SUBSCRIPTIONS_FILE"
  exit 1
fi

if ! command -v jq &>/dev/null; then
  echo "ERROR: jq is required but not installed."
  exit 1
fi

# The tests use Microsoft Entra ID (see speech/test_credentials_test.go): the pipeline sets SPEECH_ENTRA_ACCESS_TOKEN,
# and this script exports the resource ID and the region of the Unified Speech resource. The key is not exported; it is
# read only to redact it from the output.
export SPEECH_RESOURCE_ID=$(jq -jr '.UnifiedSpeechSubscription.ResourceId // empty' "$SUBSCRIPTIONS_FILE")
export SPEECH_SUBSCRIPTION_REGION=$(jq -jr '.UnifiedSpeechSubscription.Region // empty' "$SUBSCRIPTIONS_FILE")
unset SPEECH_SUBSCRIPTION_KEY
speech_subscription_key=$(jq -jr '.UnifiedSpeechSubscription.Key // empty' "$SUBSCRIPTIONS_FILE")

if [[ -z "$SPEECH_RESOURCE_ID" ]]; then
  echo "ERROR: Failed to extract UnifiedSpeechSubscription.ResourceId from $SUBSCRIPTIONS_FILE"
  exit 1
fi

if [[ -z "$SPEECH_SUBSCRIPTION_REGION" ]]; then
  echo "ERROR: Failed to extract UnifiedSpeechSubscription.Region from $SUBSCRIPTIONS_FILE"
  exit 1
fi

echo "Loaded speech resource for region: $SPEECH_SUBSCRIPTION_REGION"

# Values to redact. Empty values are left out: an empty pattern would match everywhere.
GLOBAL_STRINGS_TO_REDACT=()
for secret_value in "$speech_subscription_key" "${SPEECH_ENTRA_ACCESS_TOKEN:-}"; do
  [[ -n "$secret_value" ]] || continue
  GLOBAL_STRINGS_TO_REDACT+=("$secret_value")
  url_encoded_value=$(jq -nr --arg v "$secret_value" '$v | @uri')
  if [[ -n "$url_encoded_value" && "$url_encoded_value" != "$secret_value" ]]; then
    GLOBAL_STRINGS_TO_REDACT+=("$url_encoded_value")
  fi
done
unset secret_value url_encoded_value speech_subscription_key

redact_input_with() {
  perl -MIO::Handle -lpe \
    'BEGIN {
       STDOUT->autoflush(1);
       STDERR->autoflush(1);
       if (@ARGV) {
         $re = sprintf "(?:%s)", (join "|", map { quotemeta $_ } splice @ARGV);
         $re = qr/$re/
       }
     }
     $re and s/$re/***/gi' "$@"
}

global_redact() {
  if (( ${#GLOBAL_STRINGS_TO_REDACT[@]} == 0 )); then
    cat
    return
  fi
  redact_input_with "${GLOBAL_STRINGS_TO_REDACT[@]}"
}

export -f redact_input_with
export -f global_redact
