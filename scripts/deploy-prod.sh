#!/bin/bash
# Builds and starts the production setup with Podman and systemd, without root.
# Run it as the Linux user that owns the app: ./scripts/deploy-prod.sh
# Run it again after every change, and after renewing the certificate.
#
# Missing secrets are generated once and then kept. For alert emails, set
# ALERT_EMAIL, GRAFANA_SMTP_USER and GRAFANA_SMTP_PASSWORD the first time.
set -euo pipefail
cd "$(dirname "$(realpath "$0")")/.."
repo=$PWD
units=${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd/azlo
sockets=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
fail() { echo "ERROR: $*" >&2; exit 1; }

# --- Checks. Nothing is changed before all of them pass. ---
[ "$(id -u)" -ne 0 ] || fail "run this as a normal user, not with sudo"
[[ $repo =~ ^[A-Za-z0-9_./-]+$ ]] || fail "the project's path may only contain letters, digits and _ . / -"
version=$(podman version -f '{{.Client.Version}}') || fail "Podman is not installed"
[ "${version%%.*}" -ge 5 ] || fail "Podman 5 or newer is required, this is $version"
systemctl --user show-environment >/dev/null 2>&1 || fail "no systemd session; log in directly as $USER, not with su or sudo"
first_port=$(sed -n 's/^ListenStream=.*:\([0-9]*\)$/\1/p' quadlet/azlo-nginx.socket | sort -n | head -1)
[ "$(cat /proc/sys/net/ipv4/ip_unprivileged_port_start)" -le "$first_port" ] || fail "normal users may not use port $first_port yet. Run once:
  echo net.ipv4.ip_unprivileged_port_start=$first_port | sudo tee /etc/sysctl.d/90-azlo.conf && sudo sysctl --system"
[ "$(loginctl show-user "$USER" -p Linger --value)" = yes ] || fail "the app would stop when you log out. Run once:
  sudo loginctl enable-linger $USER"
[ "$(podman info -f '{{.Host.OCIRuntime.Name}}')" = crun ] || fail "Podman uses another runtime than crun, which cannot start all containers. Run once:
  sudo apt install crun"
[ -d /var/log/journal ] || fail "the system log is not kept on disk, so Grafana would have no logs. Run once:
  sudo mkdir -p /var/log/journal && sudo systemctl restart systemd-journald"

[ -r certs/cert.pem ] && [ -r certs/key.pem ] || fail "certs/cert.pem and certs/key.pem are required"
openssl x509 -in certs/cert.pem -noout -checkend 86400 >/dev/null || fail "certs/cert.pem has expired or expires within a day"
[ "$(openssl x509 -in certs/cert.pem -noout -pubkey)" = "$(openssl pkey -in certs/key.pem -pubout)" ] || fail "certs/key.pem does not match certs/cert.pem"
if openssl x509 -in certs/cert.pem -noout -checkhost localhost | grep -q 'does match'; then
    echo "WARNING: this is the self-signed development certificate. Browsers will reject it." >&2
fi

# --- Secrets ---
has() { podman secret exists "azlo_$1"; }
create() {
    has "$1" && return
    printf %s "$2" | podman secret create "azlo_$1" - >/dev/null
    echo "created secret azlo_$1"
}

# Database secrets belong together: a new password would not match an existing one
missing=
present=
for s in db_user db_password db_name db_host db_port database_url; do
    if has "$s"; then present+=" azlo_$s"; else missing+=" azlo_$s"; fi
done
[ -z "$missing" ] || [ -z "$present" ] || fail "some database secrets exist, but these are missing:$missing"
if [ -n "$missing" ]; then
    if podman volume exists azlo_postgres_data; then
        fail "volume azlo_postgres_data exists but its secrets do not; create them by hand with the current password"
    fi
    pw=$(openssl rand -hex 32)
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
create grafana_password "$(openssl rand -hex 16)"
create grafana_smtp_user "${GRAFANA_SMTP_USER:-unset}"
create grafana_smtp_password "${GRAFANA_SMTP_PASSWORD:-unset}"
create alert_email "${ALERT_EMAIL:-alerts@example.com}"
podman secret create --replace azlo_tls_cert certs/cert.pem >/dev/null
podman secret create --replace azlo_tls_key certs/key.pem >/dev/null

# For the alert about a certificate that expires soon
mkdir -p certs/metrics
echo "azlo_certificate_expires_seconds $(date -d "$(openssl x509 -in certs/cert.pem -noout -enddate | cut -d= -f2)" +%s)" > certs/metrics/certificate.prom
chmod 755 certs/metrics && chmod 644 certs/metrics/certificate.prom

# --- Images. The running containers keep the old ones until they restart. ---
podman build --pull=newer -t localhost/azlo-api:latest -f api-service/Containerfile api-service
podman build --pull=newer -t localhost/azlo-nginx:latest -f nginx/Containerfile .
podman build --pull=newer -t localhost/azlo-tempo:latest -f tempo/Containerfile .

# --- systemd units ---
mkdir -p "$units" "$sockets"
data_changed=
for f in quadlet/*.container quadlet/*.network; do
    name=$(basename "$f")
    new=$(sed "s|@REPO@|$repo|g" "$f")
    if [ "$new" != "$(cat "$units/$name" 2>/dev/null)" ]; then
        printf '%s\n' "$new" > "$units/$name"
        case $name in azlo-db.container | azlo-redis.container) data_changed+=" ${name%.container}.service" ;; esac
    fi
done
for i in 1 2; do ln -sfn azlo-api@.container "$units/azlo-api@$i.container"; done
cp quadlet/azlo-nginx.socket "$sockets/"
systemctl --user daemon-reload
systemctl --user enable -q azlo-nginx.socket

# --- Start. The database and Redis only restart when their own setup changed. ---
# shellcheck disable=SC2086
[ -z "$data_changed" ] || systemctl --user restart $data_changed
systemctl --user start azlo-db.service azlo-redis.service
systemctl --user restart azlo-api@1.service # Waits until it answers
sleep 5 # nginx must find its new address before the other one stops
systemctl --user restart azlo-api@2.service
sleep 5
systemctl --user start azlo-nginx.socket
systemctl --user restart azlo-nginx.service
systemctl --user restart azlo-{loki,tempo,prometheus,grafana,alloy,node-exporter,cadvisor,otel-collector}.service

# A container that crashes right after starting still counts as started, so look
# whether any of them restarts by itself during the next seconds
state() { systemctl --user show 'azlo-*.service' -p Id,ActiveState,NRestarts | paste -sd ' ' | sed 's/  /\n/g' | sort; }
before=$(state)
sleep 10
bad=$({ grep -v 'ActiveState=active' <<<"$(state)"; comm -13 <(echo "$before") <(state); } | grep -o 'azlo-[^ ]*\.service' | sort -u | paste -sd ' ') || true
[ -z "$bad" ] || fail "these keep stopping: $bad
  See why with: journalctl --user -n 50 -u <name>"

echo "Deployed. Check with: systemctl --user list-units 'azlo-*'"
if [ "$(podman secret inspect --showsecret -f '{{.SecretData}}' azlo_grafana_smtp_user)" = unset ]; then
    echo "NOTE: alerts are only shown in Grafana, as no email account is set up. See Alerts in README.md."
fi
if ! systemd-analyze cat-config systemd/journald.conf 2>/dev/null | grep -q '^MaxRetentionSec='; then
    echo "NOTE: the server's own log also holds visitors' addresses, without a time limit. To keep 30 days, run once:"
    echo "  sudo mkdir -p /etc/systemd/journald.conf.d && printf '[Journal]\nMaxRetentionSec=30day\n' | sudo tee /etc/systemd/journald.conf.d/azlo.conf && sudo systemctl restart systemd-journald"
fi
echo "Grafana password for user admin: podman secret inspect --showsecret -f '{{.SecretData}}' azlo_grafana_password"
