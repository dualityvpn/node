# Local end-to-end check

`run.sh` runs a node on loopback and connects to it with the Xray-core versions the apps ship,
using the outbound the backend sends. Nothing leaves the machine: names are placeholders that
are never resolved, and the certificates come from a CA made for the run.

```
scripts/e2e/run.sh
```

It needs Go, OpenSSL, curl, nc and Python 3. The first run builds each Xray-core version from
source (a few minutes); set `XRAY_BIN_DIR` to keep the binaries between runs.

## What runs

```
curl ─socks─▶ Xray client ─TLS+WS─▶ tlsfront (node name) ──WS──▶ Xray of the node ──▶ test web server
                          └TLS+WS─▶ tlsfront (CDN name) ─TLS+WS─┘        ▲
                                                                 gateway (cmd/gateway)
```

- **Xray of the node**: the release in `go.mod`, with `deploy/xray/config.json`. The only
  changes are local ports, a random WebSocket path, and one test-only rule that lets the tunnel
  reach the test web server on `127.0.0.1` (see `render.py`).
- **tlsfront** stands in for nginx (`deploy/nginx/site.conf`): TLS for one name, the WebSocket
  path passed on, anything else dropped. A second one plays a CDN edge with its own name and its
  own TLS connection to the node. Each logs a digest of the ClientHello it gets.
- **gateway**: built from this repository, listening on TCP, writing the same configuration file.
- **Xray client**: a SOCKS inbound and `backend-outbound.json`, the Trojan/WS/TLS outbound the
  backend builds in `create_outbound_xray` (`POST /v3/vpn/config`), field for field. The run adds
  only the test CA as a trusted certificate and, per case, a uTLS `fingerprint`.

## What it checks

1. For each client core × route (node name, CDN name) × fingerprint: 4 MiB down and 2 MiB up
   through the tunnel, the download compared byte for byte.
2. The per-user counters of the gateway match the payload (within 10%), a second user's counter
   holds only that user's traffic, and a read with `reset=true` zeroes them.
3. A loopback port outside the test rule stays unreachable; a wrong password gets nothing.
4. The gateway still reads the two Xray errors it depends on ("already exists", "not found") when
   the running Xray and the configuration file disagree.
5. A removed user is refused, also after an Xray restart; a user added through the gateway
   works after an Xray restart, from the configuration file.

The exit status is non-zero if any check fails.

## Settings

| Variable | Default | |
|---|---|---|
| `SERVER_CORE` | the xray-core version in `go.mod` | module version of the node's Xray |
| `CLIENT_CORES` | `v1.250831.0 v1.260206.0` | module versions of the apps' Xray (iOS, Android) |
| `FINGERPRINTS` | `none firefox safari` | `none` is the outbound as the backend sends it |
| `NODE_NAME`, `CDN_NAME` | `node.example.test`, `cdn.example.test` | placeholders, not resolved |
| `BASE_PORT` | `21000` | eight loopback ports from here |
| `XRAY_BIN_DIR` | temporary | keep built Xray binaries |
| `KEEP_WORK` | `0` | `1` keeps configurations and logs |

To check an Xray release before moving `go.mod` to it, pass its module version as `SERVER_CORE`;
a release without a `v1.` tag has a pseudo-version, which `go list -m
github.com/xtls/xray-core@<commit>` prints.
