#!/bin/bash
# Opens the production Grafana, which is not public, through SSH.
# Usage: scripts/grafana-tunnel.sh <ssh-host> [local-port]
# Keep it running while you use Grafana; stop it with Ctrl+C.
set -euo pipefail
host=${1:?usage: grafana-tunnel.sh <ssh-host> [local-port]}
port=${2:-3000}
[[ $port =~ ^[0-9]+$ ]] || { echo "invalid port" >&2; exit 1; }

echo "Grafana: http://localhost:$port  (Ctrl+C to stop)"
exec ssh -N -o ExitOnForwardFailure=yes -L "127.0.0.1:$port:127.0.0.1:3000" -- "$host"
