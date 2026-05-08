#!/usr/bin/env bash
# Seed an identity directly into the probod database on dkt-docker-vm.
#
# Reads:
#   contrib/dkt-docker-vm/seed-superadmin.env  (SEED_EMAIL, SEED_FULL_NAME, SEED_PASSWORD)
#   .env.dkt-docker-vm                          (AUTH_PASSWORD_PEPPER)
#
# Cross-compiles cmd/seed-superadmin for linux/amd64 locally, then runs it in a
# minimal container on the dkt-docker-vm host attached to the probo compose
# network so it can reach postgres directly. No new ports exposed.
set -euo pipefail

cd "$(dirname "$0")/../.."

ENV_PROBO=".env.dkt-docker-vm"
ENV_SEED="contrib/dkt-docker-vm/seed-superadmin.env"

[[ -f "$ENV_PROBO" ]] || { echo "missing $ENV_PROBO" >&2; exit 1; }
[[ -f "$ENV_SEED"  ]] || { echo "missing $ENV_SEED — copy seed-superadmin.env.example and edit it" >&2; exit 1; }

set -a
. "$ENV_PROBO"
. "$ENV_SEED"
set +a

: "${AUTH_PASSWORD_PEPPER:?AUTH_PASSWORD_PEPPER not set in $ENV_PROBO}"
: "${SEED_EMAIL:?SEED_EMAIL not set in $ENV_SEED}"
: "${SEED_FULL_NAME:?SEED_FULL_NAME not set in $ENV_SEED}"

GENERATED_PASSWORD=""
if [[ -z "${SEED_PASSWORD:-}" ]]; then
  GENERATED_PASSWORD="$(openssl rand -base64 24 | tr -d '/+=' | cut -c1-24)"
  SEED_PASSWORD="$GENERATED_PASSWORD"
fi
export SEED_PASSWORD

BIN_DIR="$(mktemp -d)"
trap 'rm -rf "$BIN_DIR"' EXIT
BIN="$BIN_DIR/seed-superadmin"

echo "Cross-compiling seeder for linux/amd64..." >&2
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o "$BIN" ./cmd/seed-superadmin

DOCKER_VM_HOST="${DOCKER_VM_HOST:-docker-vm}"
DOCKER_VM_USER="${DOCKER_VM_USER:-root}"
REMOTE_BIN="/tmp/seed-superadmin.$$"

echo "Copying seeder to ${DOCKER_VM_USER}@${DOCKER_VM_HOST}:${REMOTE_BIN}..." >&2
scp -q "$BIN" "${DOCKER_VM_USER}@${DOCKER_VM_HOST}:${REMOTE_BIN}"
ssh "${DOCKER_VM_USER}@${DOCKER_VM_HOST}" "chmod +x ${REMOTE_BIN}"
trap 'rm -rf "$BIN_DIR"; ssh "${DOCKER_VM_USER}@${DOCKER_VM_HOST}" "rm -f ${REMOTE_BIN}" 2>/dev/null || true' EXIT

NETWORK="probo_default"
PG_DSN="postgres://probod:probod@probo-postgres-1:5432/probod?sslmode=disable"

docker --context dkt-docker-vm run --rm -i \
  --network "$NETWORK" \
  -v "${REMOTE_BIN}:/seed-superadmin:ro" \
  -e PG_DSN="$PG_DSN" \
  -e AUTH_PASSWORD_PEPPER \
  -e SEED_EMAIL \
  -e SEED_PASSWORD \
  -e SEED_FULL_NAME \
  alpine:3.20 \
  /seed-superadmin

if [[ -n "$GENERATED_PASSWORD" ]]; then
  echo
  echo "================================================================"
  echo "Generated password (save it now — not shown again):"
  echo "  email:    $SEED_EMAIL"
  echo "  password: $GENERATED_PASSWORD"
  echo "================================================================"
fi
