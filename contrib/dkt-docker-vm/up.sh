#!/usr/bin/env bash
# Launch the probo stack on the `dkt-docker-vm` Docker context.
#
# Why a wrapper: probod-bootstrap reads OAUTH2_SERVER_SIGNING_KEY directly
# (a multi-line PEM). Compose .env files don't support multi-line values, so
# we export it via the shell here.
set -euo pipefail

cd "$(dirname "$0")/../.."

KEY_PATH="contrib/dkt-docker-vm/oauth2-signing-key.pem"
ENV_FILE=".env.dkt-docker-vm"

if [[ ! -f "$KEY_PATH" ]]; then
  echo "Generating $KEY_PATH" >&2
  openssl genrsa -out "$KEY_PATH" 2048 2>/dev/null
  chmod 600 "$KEY_PATH"
fi

set -a
. "$ENV_FILE"
set +a
export OAUTH2_SERVER_SIGNING_KEY="$(cat "$KEY_PATH")"

exec docker --context dkt-docker-vm compose \
  -f compose.prod.yaml -f compose.dkt.yaml \
  -p probo "$@"
