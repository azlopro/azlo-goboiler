#!/bin/bash
# Opens the production Grafana, which is not public, through SSH.
# Usage: scripts/grafana-tunnel.sh <ssh-host> [local-port] [stack-name]
# Keep it running while you use Grafana; stop it with Ctrl+C.
set -euo pipefail
host=${1:?usage: grafana-tunnel.sh <ssh-host> [local-port] [stack-name]}
port=${2:-3000}
stack=${3:-azlo}
[[ $port =~ ^[0-9]+$ && $stack =~ ^[A-Za-z0-9_-]+$ ]] || { echo "invalid port or stack name" >&2; exit 1; }

# The container's address on Docker's gateway bridge, which the server can reach
addr=$(ssh "$host" "sudo bash -s $stack" <<'S'
id=$(docker ps -qf "name=^${1}_grafana\." | head -1)
[ -n "$id" ] || exit 1
box=$(docker inspect -f '{{.NetworkSettings.SandboxID}}' "$id")
docker network inspect docker_gwbridge -f '{{range .Containers}}{{.Name}} {{.IPv4Address}}{{"\n"}}{{end}}' |
    awk -v n="gateway_${box:0:12}" '$1 == n { sub("/.*", "", $2); print $2 }'
S
) && [[ $addr =~ ^[0-9.]+$ ]] || { echo "could not find a running Grafana on $host" >&2; exit 1; }

echo "Grafana: http://localhost:$port  (Ctrl+C to stop)"
exec ssh -N -o ExitOnForwardFailure=yes -L "127.0.0.1:$port:$addr:3000" "$host"
