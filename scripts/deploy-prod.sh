#!/bin/bash
# Builds and deploys the production stack on this Swarm manager.
# Run from anywhere: sudo ./scripts/deploy-prod.sh [stack-name]
#
# Missing secrets are generated once and then kept. For alert emails, set
# GRAFANA_SMTP_USER and GRAFANA_SMTP_PASSWORD the first time.
set -euo pipefail
cd "$(dirname "$0")/.."
export PWD
stack=${1:-azlo}
fail() { echo "ERROR: $*" >&2; exit 1; }

[ "$(docker info -f '{{.Swarm.ControlAvailable}}')" = true ] || fail "not a Swarm manager; run: docker swarm init"
[ -r certs/cert.pem ] && [ -r certs/key.pem ] || fail "certs/cert.pem and certs/key.pem are required"
openssl x509 -in certs/cert.pem -noout -checkend 86400 >/dev/null || fail "certs/cert.pem has expired or expires within a day"
[ "$(openssl x509 -in certs/cert.pem -noout -pubkey)" = "$(openssl pkey -in certs/key.pem -pubout)" ] || fail "certs/key.pem does not match certs/cert.pem"
if openssl x509 -in certs/cert.pem -noout -checkhost localhost | grep -q 'does match'; then
    echo "WARNING: this is the self-signed development certificate. Browsers will reject it." >&2
fi

has() { docker secret inspect "$1" >/dev/null 2>&1; }
create() {
    has "$1" && return
    printf %s "$2" | docker secret create "$1" - >/dev/null
    echo "created secret $1"
}

# Database secrets belong together: a new password would not match an existing one
missing=
present=
for s in postgres_user postgres_password postgres_db db_user db_password db_name db_host db_port database_url; do
    if has "$s"; then present+=" $s"; else missing+=" $s"; fi
done
[ -z "$missing" ] || [ -z "$present" ] || fail "some database secrets exist, but these are missing:$missing"
if [ -n "$missing" ]; then
    if docker volume inspect "${stack}_postgres_data" >/dev/null 2>&1; then
        fail "volume ${stack}_postgres_data exists but its secrets do not; create them by hand with the current password"
    fi
    pw=$(openssl rand -hex 32)
    create postgres_user apiuser
    create postgres_db apidb
    create postgres_password "$pw"
    create db_user apiuser
    create db_name apidb
    create db_password "$pw"
    create db_host db
    create db_port 5432
    create database_url "postgres://apiuser:$pw@db:5432/apidb?sslmode=require"
fi
create app_secret "$(openssl rand -hex 32)"
create redis_host redis
create redis_port 6379
create redis_password "$(openssl rand -hex 32)"
create grafana_smtp_user "${GRAFANA_SMTP_USER:-unset}"
create grafana_smtp_password "${GRAFANA_SMTP_PASSWORD:-unset}"

export GRAFANA_ADMIN_USER=${GRAFANA_ADMIN_USER:-admin}
if [ -z "${GRAFANA_ADMIN_PASSWORD:-}" ]; then
    GRAFANA_ADMIN_PASSWORD=$(openssl rand -hex 16)
    echo "Grafana password for a new installation: $GRAFANA_ADMIN_PASSWORD"
fi
export GRAFANA_ADMIN_PASSWORD

# A new tag per deploy, so Swarm replaces the running containers
IMAGE_TAG=$(date +%Y%m%d%H%M%S)
export IMAGE_TAG
docker compose -f docker-compose.prod.yml build --pull api nginx tempo
docker stack deploy --resolve-image never -c docker-compose.prod.yml "$stack"
echo "Deployed. Check with: docker stack services $stack"
