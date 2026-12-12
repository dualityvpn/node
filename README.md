<div align="center">

<img src="https://dualityvpn.io/icon-192.png" width="96" height="96" alt="Duality VPN">

# Duality VPN node

The gateway and the server configuration of a VPN server: a Go control API in front of
one Xray instance, with the Xray, nginx, systemd and sysctl files of a node.

[![Licence: GPL-3.0](https://img.shields.io/badge/licence-GPL--3.0-blue.svg)](LICENSE)
![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8.svg)
![Platform: Linux](https://img.shields.io/badge/platform-Linux-lightgrey.svg)

<sub>The apps that use it</sub><br>
<a href="https://apps.apple.com/app/apple-store/id6752567973?pt=128119500&ct=github-node&mt=8"><img src="https://tools.applemediaservices.com/api/badges/download-on-the-app-store/black/en-us?size=250x83" alt="Download on the App Store" height="40"></a>
<a href="https://dualityvpn.io/download?utm_source=github&utm_medium=readme&utm_campaign=open-source&utm_content=node"><img src="https://play.google.com/intl/en_us/badges/static/images/badges/en_badge_web_generic.png" alt="Get it on Google Play" height="60"></a>

[Website](https://dualityvpn.io/?utm_source=github&utm_medium=readme&utm_campaign=open-source&utm_content=node) ·
[App Store](https://apps.apple.com/app/apple-store/id6752567973?pt=128119500&ct=github-node&mt=8) ·
[Google Play](https://dualityvpn.io/download?utm_source=github&utm_medium=readme&utm_campaign=open-source&utm_content=node)

[Backend](https://github.com/dualityvpn/backend) ·
[Site](https://github.com/dualityvpn/site) ·
[iOS and macOS](https://github.com/dualityvpn/ios) ·
[Android and Windows](https://github.com/dualityvpn/flutter) ·
[Config](https://github.com/dualityvpn/config) ·
**Node**

</div>

This repository is what a VPN server is built from, one of the six repositories linked
above that the running service is built from; servers are moved to its layout as they are rebuilt.
A node works behind any backend that can send HTTP requests.

## Features

| What | Mechanism |
|---|---|
| Tunnel | Trojan over WebSocket. nginx terminates TLS 1.2/1.3 on port 443 and proxies one path to the Xray inbound on `127.0.0.1:20000` (`deploy/nginx/site.conf`, `deploy/xray/config.json`) |
| Granting and revoking access | `POST` / `DELETE /api/v1/users/`: the gateway writes the user to the client list in the Xray configuration file, then adds it to the running Xray over gRPC (`AlterInbound`); see [How it works](#how-it-works) for the order and the undo (`internal/gateway/users.go`) |
| Users survive an Xray restart | the client list is kept in the Trojan inbound of the Xray configuration file; it is written to a temporary file, synced and renamed over the original (`internal/xray/clients.go`) |
| Traffic accounting | per-user and per-inbound byte counters read from the Xray `StatsService`, optionally reset on read (`internal/gateway/stats.go`) |
| Restart | `POST /api/v1/system/restart` writes to a file that a systemd path unit watches; the unit restarts Xray and nginx as root and the gateway waits for Xray to come back (`internal/gateway/system.go`, `deploy/systemd/`) |
| Outbound rules | Connections to loopback, private, link-local and multicast addresses, and BitTorrent, are dropped. Everything else goes out to the internet from the server's own IP (`deploy/xray/config.json`: `routing`) |
| No reply to scans | a TLS request without the server's name gets a throwaway certificate and a closed connection (`return 444`); so does any path other than the tunnel and API paths |
| Gateway isolation | Unix socket with mode 660, own system user, empty capability set, file system read-only except the Xray configuration directory and `/run/vpn-node` (`deploy/systemd/vpn-node.service`) |
| Logs | No access log and no DNS log; see [Privacy and security facts](#privacy-and-security-facts) |

Not implemented: the gateway has no authentication of its own. Access control is the socket's file
permissions plus HTTP basic authentication in nginx.

## How it works

```
 app ──TLS :443──▶ nginx ──▶ Xray ──▶ internet
                               ▲ gRPC 127.0.0.1:5009, config file
 backend ──HTTPS──▶ nginx ──▶ gateway      grant and revoke access,
                                           read the byte counters
```

With the published configuration the gateway has no network port: it listens on the Unix socket
`/run/vpn-node/gateway.sock`, which nginx opens as a member of the `vpn-node` group. The backend
reaches it through nginx, on a path that differs on every server, with a password. The gateway
runs as the unprivileged user `vpn-node`. It reaches Xray in two ways: the Xray gRPC API on the
loopback interface, unencrypted, and the Xray configuration file.

```
.
├── cmd/
│   └── gateway/            entry point: configuration, listener, HTTP server, shutdown
├── internal/
│   ├── config/             reads and validates the gateway configuration file
│   ├── gateway/            HTTP API: users, traffic counters, restart
│   └── xray/               Xray gRPC client and the client list in the Xray config file
├── deploy/
│   ├── xray/config.json    Xray configuration of a node
│   ├── nginx/              nginx.conf, the site in front of Xray (site.conf) and the HTTP-only
│   │                       site used until the certificate is there (site-http.conf)
│   ├── gateway/            gateway configuration file (config.yaml)
│   ├── systemd/            gateway service and the units that restart Xray and nginx for it
│   ├── sysctl/             kernel network settings
│   └── certbot/            hook that reloads nginx after a certificate renewal
├── examples/
│   └── digitalocean/       Terraform for one node on DigitalOcean, Ansible for its SSH access
├── LICENSE
└── SECURITY.md
```

- `internal/gateway` depends on three interfaces it declares (`XrayAPI`, `ClientStore`,
  `Restarter`); `internal/xray` implements the first two and knows nothing of HTTP.
- A user is stored in the file first and in the running Xray second. A failure of the second step
  undoes the first, so the two do not disagree. "Already exists" on add and "not found" on remove
  from Xray count as success.
- A failed request answers with a short message; the cause goes to the log only
  (`internal/gateway/handler.go`: `fail`).
- The files under `deploy/` are templates. `${domain}`, `${ws_path}` and `${http_api_path}` are
  filled in for each server.

### Gateway API

Paths as the gateway sees them; nginx strips the `/${http_api_path}` prefix.

| Method and path | What it does | Answers |
|---|---|---|
| `POST /api/v1/users/` | Adds a user to the node. Body: `{"email", "inboundTag", "password"}` | 201; 400 for a bad body or a user that exists |
| `DELETE /api/v1/users/` | Removes a user from the node. Body: `{"email", "inboundTag"}` | 204; 404 for an unknown user |
| `GET /api/v1/stats/combined` | Byte counters of the inbound and of each user. Query: `inbound` (default `inbound`), `reset=true` | 200 `{"inbound": {"uplink", "downlink"}, "users": {"<id>": {"uplink", "downlink"}}}` |
| `GET /api/v1/stats/query` | Byte counters by name. Query: `pattern`, `reset=true` | 200 `{"stats": [{"name", "value"}]}` |
| `POST /api/v1/system/restart` | Restarts Xray and nginx; waits up to 30 seconds | 201; 400 when the services did not restart |
| `GET /health` | Liveness check | 200 `{"status": "healthy"}` |

`email` is the user id under the name Xray gives it. The id and the inbound tag match
`^[A-Za-z0-9._@-]{1,128}$`, the password is 1 to 256 bytes, a request body at most 16 KiB. The
user paths work with and without the trailing slash. Errors have the body `{"code", "message"}`;
an internal failure is 500.

## Build

Go 1.27.5 or newer (`go.mod`).

```
go build -o vpn-node ./cmd/gateway
```

Not in the repository: Xray and nginx themselves (installed on the server), the TLS certificate,
the basic-authentication password file, and the values of the three template variables.

## Run

On a Linux server with systemd, Xray and nginx installed:

1. Build the gateway and put the binary in `/opt/vpn-node/`.
2. Create two system users, `vpn-node` and `xray`, and add nginx's user (`www-data` in
   `deploy/nginx/nginx.conf`) to the `vpn-node` group. Run Xray as `xray`.
3. Copy the files from `deploy/` to their places, replacing `${domain}`, `${ws_path}` and
   `${http_api_path}` with your domain and two random paths:

   | File | Goes to |
   |---|---|
   | `deploy/xray/config.json` | `/usr/local/etc/xray/config.json`, owner `vpn-node:xray`, mode 640, in a directory with mode 2750 |
   | `deploy/nginx/nginx.conf` | `/etc/nginx/nginx.conf` |
   | `deploy/nginx/site.conf` | `/etc/nginx/conf.d/` |
   | `deploy/gateway/config.yaml` | `/opt/vpn-node/config/config.yaml` |
   | `deploy/systemd/*` | `/etc/systemd/system/` |
   | `deploy/sysctl/99-vpn-node.conf` | `/etc/sysctl.d/` |

4. Get a certificate for the domain (`site.conf` reads it from `/etc/letsencrypt/live/${domain}/`
   and serves ACME challenges from `/var/www/${domain}/html`), make a throwaway one for the
   default server (`/etc/nginx/default-server.crt` and `.key`), and set a password for the API
   path (`/etc/nginx/.htpasswd`).
5. Start `xray`, `vpn-node`, `vpn-node-restart.path` and `nginx`.

Then, from your backend:

```
# grant access
curl -u admin:PASSWORD -X POST https://DOMAIN/API_PATH/api/v1/users/ \
     -d '{"email":"<user id>","inboundTag":"inbound","password":"<connection password>"}'

# traffic of every user, resetting the counters
curl -u admin:PASSWORD "https://DOMAIN/API_PATH/api/v1/stats/combined?reset=true"

# revoke access
curl -u admin:PASSWORD -X DELETE https://DOMAIN/API_PATH/api/v1/users/ \
     -d '{"email":"<user id>","inboundTag":"inbound"}'
```

A client connects with Trojan over WebSocket and TLS to `DOMAIN:443`, path `/WS_PATH`, with the
connection password.

### Deploying a node

[`examples/digitalocean/`](examples/digitalocean) does the steps above for one DigitalOcean
droplet: Terraform creates the server, cloud-init installs it from the files of `deploy/` and
builds the gateway from this repository, and an Ansible playbook sets up accounts and SSH with keys
only. It is derived from the configuration the operator deploys its servers with and has not been
run end to end; its README says what was checked.

## Tests

```
go build ./...
go vet ./...
go test -race ./...
```

The tests cover the gateway API, the client list file and the configuration loader. The gRPC calls
to Xray have no automated test; one test checks the type names of the messages sent to it. CI
(`.github/workflows/ci.yml`) runs `gofmt -l`, `go vet`, `go test -race` and `govulncheck` on every
push and pull request.

## Configuration

Gateway: `deploy/gateway/config.yaml`, read from the path of the `--config` flag (default
`./config/config.yaml`).

| Key | What it is | Published value |
|---|---|---|
| `server.socket` | Unix socket to listen on. When set, `server.address` and `server.port` are not used | `/run/vpn-node/gateway.sock` |
| `server.address`, `server.port` | TCP address to listen on when no socket is set; required then | not set |
| `grpc.user_service_address` | address of the Xray API listener; required | `127.0.0.1:5009` |
| `xray.config_path` | Xray configuration file that holds the client list | not set; defaults to `/usr/local/etc/xray/config.json` |
| `restart.trigger_path` | file watched by `vpn-node-restart.path`. When empty the gateway runs `systemctl restart` itself, which needs root | `/run/vpn-node/restart` |

Template variables of `deploy/`:

| Variable | Used in | What it is |
|---|---|---|
| `${domain}` | `nginx/site.conf`, `nginx/site-http.conf` | host name of the server and of its certificate |
| `${ws_path}` | `nginx/site.conf`, `xray/config.json` | path of the WebSocket tunnel |
| `${http_api_path}` | `nginx/site.conf` | path prefix of the gateway API |

The gateway logs JSON lines to standard output. `deploy/sysctl/99-vpn-node.conf` disables IPv6 and
packet forwarding and raises socket buffer and backlog limits.

## Built on

| Component | What it does here | Upstream | Licence |
|---|---|---|---|
| Xray-core | The tunnel: Trojan over WebSocket, run as a separate process. The gateway imports its gRPC API definitions and the Trojan account type | [XTLS/Xray-core](https://github.com/XTLS/Xray-core) | MPL-2.0 |
| nginx | Accepts connections on port 443, terminates TLS, authenticates API calls | [nginx.org](https://nginx.org) | BSD-2-Clause |
| gRPC-Go | Gateway to Xray | [grpc/grpc-go](https://github.com/grpc/grpc-go) | Apache-2.0 |
| yaml.v3 | Gateway configuration | [go-yaml/yaml](https://github.com/go-yaml/yaml) | MIT, Apache-2.0 |
| systemd | Runs and sandboxes the gateway, restarts Xray and nginx on request | [systemd/systemd](https://github.com/systemd/systemd) | LGPL-2.1-or-later |
| Go | Language, standard library HTTP server | [go.dev](https://go.dev) | BSD-3-Clause |

The other modules in `go.mod` are indirect dependencies of Xray-core and gRPC-Go. The Trojan
protocol comes from [trojan-gfw/trojan](https://github.com/trojan-gfw/trojan).

## Privacy and security facts

What a node records:

| | Recorded | Where to check |
|---|---|---|
| Sites and addresses a user connects to | No | `deploy/xray/config.json`: `"access": "none"` |
| The address a user connects from, and when | No | `deploy/nginx/nginx.conf`: `access_log off`, error log to `/dev/null`; `site.conf` does not pass the client address to Xray |
| DNS queries | Not by Xray | `deploy/xray/config.json`: no `dnsLog` |
| Bytes sent and received per user | Yes, as two counters | `statsUserUplink`, `statsUserDownlink`; read in `internal/gateway/stats.go` |
| Who may connect to this node | Yes, an id and a password per user | `internal/xray/clients.go` |
| Calls from the backend to the gateway | No. A failed call leaves its cause in the journal | `internal/gateway/handler.go`: `fail` |

The byte counters exist to apply the traffic limit of the free plan. The user id is a random UUID
that the backend makes for this purpose. It is not an email address or an account name.

What the table does not cover:

- **Timing.** `GET /api/v1/stats/combined?reset=true` returns the counters and sets them to zero.
  The backend calls it every few seconds, so it can tell when a user was sending traffic, though
  not where to.
- **DNS.** A node resolves the names users connect to through the resolver configured on the
  server, by default the hosting provider's. Xray does not log the queries; what the resolver's
  operator keeps is outside this repository.
- **Sniffing.** Xray reads the first bytes of a connection to tell its protocol and host name
  (`sniffing` with `routeOnly`). It uses this only to pick a routing rule: BitTorrent is refused,
  and loopback or private addresses are refused so that a user cannot reach the node's own
  services. Nothing is written.
- **Passwords at rest.** Connection passwords are stored in plain text in the Xray configuration
  file, readable by the `vpn-node` user and the `xray` group.
- **Xray errors.** Xray's error log is on at level `error` (`deploy/xray/config.json`). Where it
  is kept depends on how Xray is run on the server.

What is not here: the list of servers, their addresses and the tooling that creates them stay
private. They say where the servers are, and publishing them would make the servers easy to block.

What counts as a vulnerability here, the limits that are known already, and how to report one:
[SECURITY.md](SECURITY.md).

## Licence

[GPL-3.0](LICENSE).

Copyright (C) 2026 Duality VPN. The source files are marked `GPL-3.0-only`. The licence covers the
code and the configuration files. The Duality VPN name and logo are not licensed under it.
