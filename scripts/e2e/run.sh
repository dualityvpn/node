#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Duality VPN
#
# Local end-to-end check of a node: Xray-core of the node against the Xray-core versions the apps
# ship, with the outbound the backend sends, on loopback only. See scripts/e2e/README.md.
#
# Usage: scripts/e2e/run.sh
#
# Settings (environment):
#   SERVER_CORE   xray-core module version of the node (default: the one in go.mod)
#   CLIENT_CORES  xray-core module versions of the apps, space-separated
#   FINGERPRINTS  uTLS fingerprints to try, space-separated; "none" is the outbound as sent today
#   NODE_NAME     server name of the node (placeholder; nothing is resolved)
#   CDN_NAME      server name of the CDN edge in front of the node (placeholder)
#   BASE_PORT     first of eight loopback ports the check uses
#   XRAY_BIN_DIR  keep the built Xray binaries here between runs (default: a temporary directory)
#   KEEP_WORK     1 keeps the working directory with the configurations and logs
set -euo pipefail

REPO=$(cd "$(dirname "$0")/../.." && pwd)
HERE="$REPO/scripts/e2e"

SERVER_CORE=${SERVER_CORE:-$(cd "$REPO" && go list -m -f '{{.Version}}' github.com/xtls/xray-core)}
CLIENT_CORES=${CLIENT_CORES:-"v1.250831.0 v1.260206.0"}
FINGERPRINTS=${FINGERPRINTS:-"none firefox safari"}
NODE_NAME=${NODE_NAME:-node.example.test}
CDN_NAME=${CDN_NAME:-cdn.example.test}
BASE_PORT=${BASE_PORT:-21000}
KEEP_WORK=${KEEP_WORK:-0}

XRAY_PORT=$BASE_PORT
API_PORT=$((BASE_PORT + 1))
GATEWAY_PORT=$((BASE_PORT + 2))
NODE_FRONT_PORT=$((BASE_PORT + 3))
CDN_FRONT_PORT=$((BASE_PORT + 4))
HTTP_PORT=$((BASE_PORT + 5))
DROPPED_HTTP_PORT=$((BASE_PORT + 6))
SOCKS_PORT=$((BASE_PORT + 7))

BLOB_BYTES=$((4 * 1024 * 1024))
UPLOAD_BYTES=$((2 * 1024 * 1024))

WORK=$(mktemp -d "${TMPDIR:-/tmp}/node-e2e.XXXXXX")
XRAY_BIN_DIR=${XRAY_BIN_DIR:-$WORK/bin}
PIDS=""
SERVER_PID=""
FAILURES=0

cleanup() {
    for pid in $PIDS $SERVER_PID; do
        kill "$pid" 2>/dev/null || true
    done
    wait 2>/dev/null || true
    if [ "$KEEP_WORK" = 1 ]; then
        echo "working directory kept: $WORK"
    else
        rm -rf "$WORK"
    fi
}
trap cleanup EXIT

log() { printf '%s\n' "$*" >&2; }

check() {
    local description=$1 expected=$2 actual=$3
    if [ "$expected" = "$actual" ]; then
        printf 'PASS  %s\n' "$description" | tee -a "$WORK/results"
    else
        printf 'FAIL  %s (expected %s, got %s)\n' "$description" "$expected" "$actual" | tee -a "$WORK/results"
        FAILURES=$((FAILURES + 1))
    fi
}

wait_port() {
    local port=$1 tries=0
    until nc -z 127.0.0.1 "$port" 2>/dev/null; do
        tries=$((tries + 1))
        if [ $tries -gt 100 ]; then
            log "nothing listens on port $port"
            return 1
        fi
        sleep 0.1
    done
}

start() {
    local name=$1
    shift
    "$@" >"$WORK/$name.log" 2>&1 &
    PIDS="$PIDS $!"
}

# build_xray <module version>: prints the path of an Xray binary of that version.
build_xray() {
    local version=$1 dir="$XRAY_BIN_DIR/$1"
    if [ ! -x "$dir/xray" ]; then
        mkdir -p "$dir"
        log "building Xray-core $version"
        (cd "$WORK" && GOBIN="$dir" CGO_ENABLED=0 go install -trimpath "github.com/xtls/xray-core/main@$version")
        mv "$dir/main" "$dir/xray"
    fi
    printf '%s\n' "$dir/xray"
}

random_hex() { openssl rand -hex "$1"; }

new_uuid() { python3 -I -c 'import uuid; print(uuid.uuid4())'; }

make_certificates() {
    openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=e2e test CA" \
        -keyout "$WORK/ca.key" -out "$WORK/ca.pem" 2>/dev/null
    local name
    for name in "$NODE_NAME" "$CDN_NAME"; do
        openssl req -newkey rsa:2048 -nodes -subj "/CN=$name" \
            -keyout "$WORK/$name.key" -out "$WORK/$name.csr" 2>/dev/null
        printf 'subjectAltName=DNS:%s\nextendedKeyUsage=serverAuth\n' "$name" >"$WORK/$name.ext"
        openssl x509 -req -in "$WORK/$name.csr" -CA "$WORK/ca.pem" -CAkey "$WORK/ca.key" \
            -CAcreateserial -days 1 -extfile "$WORK/$name.ext" -out "$WORK/$name.pem" 2>/dev/null
    done
}

start_server_xray() {
    "$SERVER_XRAY" run -c "$WORK/server.json" >>"$WORK/server-xray.log" 2>&1 &
    SERVER_PID=$!
    wait_port "$XRAY_PORT"
    wait_port "$API_PORT"
}

stop_server_xray() {
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
    SERVER_PID=""
}

gateway() {
    local method=$1 path=$2 body=${3:-}
    curl -s -o "$WORK/gateway-response" -w '%{http_code}' -X "$method" \
        -H 'Content-Type: application/json' ${body:+--data "$body"} \
        "http://127.0.0.1:$GATEWAY_PORT$path"
}

user_body() { printf '{"inboundTag":"inbound","email":"%s","password":"%s"}' "$1" "${2:-}"; }

# user_traffic <user id> <uplink|downlink>: the counter of one user, from the gateway.
user_traffic() {
    gateway GET /api/v1/stats/combined >/dev/null
    python3 -I -c 'import json, sys; users = json.load(open(sys.argv[1]))["users"]; print(users.get(sys.argv[2], {}).get(sys.argv[3], 0))' \
        "$WORK/gateway-response" "$1" "$2"
}

# transfer <client binary> <route> <fingerprint> <user id> <password> [target port]
# Starts a client, downloads the test file and uploads the test body through it. Prints
# "<bytes down> <bytes up>", or "failed" if either transfer did not complete.
transfer() {
    local client=$1 route=$2 fingerprint=$3 user_id=$4 password=$5 target_port=${6:-$HTTP_PORT}
    local port=$NODE_FRONT_PORT server_name=$NODE_NAME
    if [ "$route" = cdn ]; then
        port=$CDN_FRONT_PORT
        server_name=$CDN_NAME
    fi

    python3 -I "$HERE/render.py" client --template "$HERE/backend-outbound.json" \
        --port "$port" --password "$password" --user-id "$user_id" --ws-path "$WS_PATH" \
        --server-name "$server_name" --ca "$WORK/ca.pem" --fingerprint "$fingerprint" \
        --socks-port "$SOCKS_PORT" >"$WORK/client.json"

    "$client" run -c "$WORK/client.json" >>"$WORK/client.log" 2>&1 &
    local client_pid=$!
    if ! wait_port "$SOCKS_PORT"; then
        kill "$client_pid" 2>/dev/null || true
        echo failed
        return
    fi

    local proxy="socks5h://127.0.0.1:$SOCKS_PORT" down up result
    rm -f "$WORK/received"
    down=$(curl -s --max-time 30 -x "$proxy" -o "$WORK/received" -w '%{size_download}' \
        "http://127.0.0.1:$target_port/blob" || true)
    up=$(curl -s --max-time 30 -x "$proxy" --data-binary "@$WORK/upload" \
        -H 'Content-Type: application/octet-stream' "http://127.0.0.1:$target_port/sink" || true)

    kill "$client_pid" 2>/dev/null || true
    wait "$client_pid" 2>/dev/null || true

    if [ -f "$WORK/received" ] && cmp -s "$WORK/received" "$WORK/blob" && [ "$up" = "$UPLOAD_BYTES" ]; then
        result="$down $up"
    else
        result=failed
    fi
    printf '%s\n' "$result"
}

# last_hello <route>: the digest of the last ClientHello the front of that route got.
last_hello() {
    local front=node-front
    [ "$1" = cdn ] && front=cdn-front
    grep 'client hello' "$WORK/$front.log" | tail -1 | sed -E 's/.*digest=([0-9a-f]+).*/\1/'
}

mb() { python3 -I -c 'import sys; print(f"{int(sys.argv[1]) / 1048576:.2f}")' "$1"; }

# --- Setup -------------------------------------------------------------------------------------

log "working directory: $WORK"
SERVER_XRAY=$(build_xray "$SERVER_CORE")
CLIENT_XRAYS=""
for core in $CLIENT_CORES; do
    CLIENT_XRAYS="$CLIENT_XRAYS $(build_xray "$core")"
done
(cd "$REPO" && go build -o "$WORK/gateway" ./cmd/gateway && go build -o "$WORK/tlsfront" ./scripts/e2e/tlsfront)

make_certificates
WS_PATH=$(random_hex 8)
head -c "$BLOB_BYTES" /dev/urandom >"$WORK/blob"
head -c "$UPLOAD_BYTES" /dev/urandom >"$WORK/upload"

python3 -I "$HERE/render.py" server --template "$REPO/deploy/xray/config.json" --ws-path "$WS_PATH" \
    --inbound-port "$XRAY_PORT" --api-port "$API_PORT" --allow-port "$HTTP_PORT" >"$WORK/server.json"
"$SERVER_XRAY" run -test -c "$WORK/server.json" >"$WORK/server-test.log" 2>&1 ||
    { cat "$WORK/server-test.log" >&2; exit 1; }

cat >"$WORK/gateway.yaml" <<EOF
server:
  address: "127.0.0.1"
  port: "$GATEWAY_PORT"
grpc:
  user_service_address: "127.0.0.1:$API_PORT"
xray:
  config_path: "$WORK/server.json"
restart:
  trigger_path: "$WORK/restart-trigger"
EOF

start_server_xray
start gateway "$WORK/gateway" -config "$WORK/gateway.yaml"
start node-front "$WORK/tlsfront" -listen "127.0.0.1:$NODE_FRONT_PORT" -name "$NODE_NAME" \
    -cert "$WORK/$NODE_NAME.pem" -key "$WORK/$NODE_NAME.key" -path "/$WS_PATH" \
    -backend "http://127.0.0.1:$XRAY_PORT"
start cdn-front "$WORK/tlsfront" -listen "127.0.0.1:$CDN_FRONT_PORT" -name "$CDN_NAME" \
    -cert "$WORK/$CDN_NAME.pem" -key "$WORK/$CDN_NAME.key" -path "/$WS_PATH" \
    -backend "https://127.0.0.1:$NODE_FRONT_PORT" -backend-name "$NODE_NAME" -backend-ca "$WORK/ca.pem"
start httpd python3 -I "$HERE/httpd.py" --port "$HTTP_PORT" --blob "$WORK/blob"
start dropped-httpd python3 -I "$HERE/httpd.py" --port "$DROPPED_HTTP_PORT" --blob "$WORK/blob"
for port in "$GATEWAY_PORT" "$NODE_FRONT_PORT" "$CDN_FRONT_PORT" "$HTTP_PORT" "$DROPPED_HTTP_PORT"; do
    wait_port "$port"
done

SERVER_VERSION=$("$SERVER_XRAY" version | head -1 | cut -d' ' -f2)
log "node: Xray-core $SERVER_VERSION"

# --- Users and the transport matrix ------------------------------------------------------------

USER_A=$(new_uuid)
PASSWORD_A=$(random_hex 16)
check "add user A" 201 "$(gateway POST /api/v1/users "$(user_body "$USER_A" "$PASSWORD_A")")"
check "add user A again is refused" 400 "$(gateway POST /api/v1/users "$(user_body "$USER_A" "$PASSWORD_A")")"

printf '\n%-10s %-6s %-11s %-9s %-9s %-9s %s\n' "client" "route" "fingerprint" "hello" "down MB" "up MB" "result" | tee -a "$WORK/matrix"
EXPECTED_DOWN=0
EXPECTED_UP=0
for client in $CLIENT_XRAYS; do
    client_version=$("$client" version | head -1 | cut -d' ' -f2)
    for route in direct cdn; do
        for fingerprint in $FINGERPRINTS; do
            result=$(transfer "$client" "$route" "$fingerprint" "$USER_A" "$PASSWORD_A")
            if [ "$result" = failed ]; then
                printf '%-10s %-6s %-11s %-9s %-9s %-9s %s\n' "$client_version" "$route" "$fingerprint" "$(last_hello "$route")" - - FAIL | tee -a "$WORK/matrix"
                FAILURES=$((FAILURES + 1))
                continue
            fi
            set -- $result
            EXPECTED_DOWN=$((EXPECTED_DOWN + $1))
            EXPECTED_UP=$((EXPECTED_UP + $2))
            printf '%-10s %-6s %-11s %-9s %-9s %-9s %s\n' "$client_version" "$route" "$fingerprint" "$(last_hello "$route")" "$(mb "$1")" "$(mb "$2")" PASS | tee -a "$WORK/matrix"
        done
    done
done
echo

# --- Traffic counters ---------------------------------------------------------------------------

DOWN_A=$(user_traffic "$USER_A" downlink)
UP_A=$(user_traffic "$USER_A" uplink)
log "user A counters: downlink $DOWN_A, uplink $UP_A; payload down $EXPECTED_DOWN, up $EXPECTED_UP"
check "user A downlink counts at least the payload" true "$([ "$DOWN_A" -ge "$EXPECTED_DOWN" ] && echo true || echo false)"
check "user A uplink counts at least the payload" true "$([ "$UP_A" -ge "$EXPECTED_UP" ] && echo true || echo false)"
check "user A counters are within 10% of the payload" true "$(python3 -I -c 'import sys; d, u, ed, eu = map(int, sys.argv[1:]); print(str(d <= ed * 1.1 and u <= eu * 1.1).lower())' "$DOWN_A" "$UP_A" "$EXPECTED_DOWN" "$EXPECTED_UP")"

check "inbound counters answer" 200 "$(gateway GET '/api/v1/stats/query?pattern=inbound%3E%3E%3Einbound')"

USER_B=$(new_uuid)
PASSWORD_B=$(random_hex 16)
LAST_CLIENT=${CLIENT_XRAYS##* }
check "add user B" 201 "$(gateway POST /api/v1/users "$(user_body "$USER_B" "$PASSWORD_B")")"
check "user B transfers" true "$([ "$(transfer "$LAST_CLIENT" direct none "$USER_B" "$PASSWORD_B")" != failed ] && echo true || echo false)"
DOWN_B=$(user_traffic "$USER_B" downlink)
check "user B counter holds only B's traffic" true "$([ "$DOWN_B" -ge "$BLOB_BYTES" ] && [ "$DOWN_B" -lt $((BLOB_BYTES * 2)) ] && echo true || echo false)"
check "user A counter did not move" "$DOWN_A" "$(user_traffic "$USER_A" downlink)"

check "read and reset counters" 200 "$(gateway GET '/api/v1/stats/combined?reset=true')"
check "user B counter is zero after the reset" 0 "$(user_traffic "$USER_B" downlink)"

# --- Rules of the published configuration -------------------------------------------------------

check "a loopback port outside the test rule stays dropped" failed \
    "$(transfer "$LAST_CLIENT" direct none "$USER_B" "$PASSWORD_B" "$DROPPED_HTTP_PORT")"
check "a wrong password gets nothing" failed "$(transfer "$LAST_CLIENT" direct none "$USER_B" "wrong-$PASSWORD_B")"

# --- Gateway and Xray out of step ---------------------------------------------------------------
# The gateway reads two Xray API errors from their text ("already exists", "not found"). Make
# the running Xray disagree with the gateway's file and check that both are still recognised.

USER_C=$(new_uuid)
PASSWORD_C=$(random_hex 16)
printf '{"inbounds":[{"tag":"inbound","protocol":"trojan","settings":{"clients":[{"email":"%s","password":"%s"}]}}]}' \
    "$USER_C" "$PASSWORD_C" >"$WORK/user-c.json"
API_COMMANDS=$("$SERVER_XRAY" help api 2>&1 || true)
if printf '%s\n' "$API_COMMANDS" | grep -Eq '^[[:space:]]+adu[[:space:]]'; then
    "$SERVER_XRAY" api adu --server="127.0.0.1:$API_PORT" "$WORK/user-c.json" >>"$WORK/xray-api.log" 2>&1
    check "add a user Xray already has" 201 "$(gateway POST /api/v1/users "$(user_body "$USER_C" "$PASSWORD_C")")"
    "$SERVER_XRAY" api rmu --server="127.0.0.1:$API_PORT" -tag=inbound "$USER_C" >>"$WORK/xray-api.log" 2>&1
    check "remove a user Xray no longer has" 204 "$(gateway DELETE /api/v1/users "$(user_body "$USER_C")")"
else
    echo "SKIP  this Xray has no \"api adu\" command to put it out of step" | tee -a "$WORK/results"
fi

# --- Revoke and restart --------------------------------------------------------------------------

check "remove user A" 204 "$(gateway DELETE /api/v1/users "$(user_body "$USER_A")")"
check "remove user A again is 404" 404 "$(gateway DELETE /api/v1/users "$(user_body "$USER_A")")"
check "user A is refused after removal" failed "$(transfer "$LAST_CLIENT" direct none "$USER_A" "$PASSWORD_A")"

stop_server_xray
start_server_xray
check "after an Xray restart user B still works (configuration file)" true \
    "$([ "$(transfer "$LAST_CLIENT" direct none "$USER_B" "$PASSWORD_B")" != failed ] && echo true || echo false)"
check "after an Xray restart user A is still refused" failed "$(transfer "$LAST_CLIENT" direct none "$USER_A" "$PASSWORD_A")"

echo
if [ "$FAILURES" -gt 0 ]; then
    echo "$FAILURES check(s) failed. Logs: rerun with KEEP_WORK=1." >&2
    exit 1
fi
echo "All checks passed: node Xray-core $SERVER_VERSION."
