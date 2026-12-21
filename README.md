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
[Google Play](https://play.google.com/store/apps/details?id=com.fprojects.duality&referrer=utm_source%3Dgithub%26utm_medium%3Dreadme%26utm_campaign%3Dopen-source%26utm_content%3Dnode)

[Backend](https://github.com/dualityvpn/backend) ·
[Site](https://github.com/dualityvpn/site) ·
[iOS and macOS](https://github.com/dualityvpn/ios) ·
[Android and Windows](https://github.com/dualityvpn/flutter) ·
[Config](https://github.com/dualityvpn/config) ·
**Node**

</div>

This repository is what a VPN server is built from, one of the six repositories linked above that
the running service is built from. The gateway grants and revokes access in Xray and reads the
per-user byte counters; nginx in front terminates TLS for the Trojan over WebSocket tunnel. A node
works behind any backend that can send HTTP requests.

## Features

- Trojan over WebSocket and TLS 1.2/1.3 on port 443, served by Xray behind nginx.
- Users added and removed over an HTTP API, kept in the Xray configuration file so they survive a
  restart, and in the running Xray over gRPC.
- Per-user and per-inbound byte counters, optionally reset on read.
- Restart of Xray and nginx through a systemd path unit, without root in the gateway.
- Loopback, private, link-local and multicast addresses and BitTorrent are dropped.
- No access log and no DNS log.
- The gateway listens on a Unix socket, as its own user, with an empty capability set and a
  read-only file system except two directories.

The gateway has no authentication of its own: access control is the socket's file permissions
plus HTTP basic authentication in nginx.

## Quickstart

Go 1.27.5 or newer.

```
go build -o vpn-node ./cmd/gateway
go test -race ./...
```

To put it on a server, see [Deploying a node](https://github.com/dualityvpn/node/wiki/Deploying-a-Node), or
[`examples/digitalocean/`](examples/digitalocean) for Terraform that builds one droplet.

## DNS leak test service

`cmd/dnsleak` is a separate program, not part of a node: the server side of the site's DNS leak
test. It is an authoritative name server for a delegated zone that notes which resolvers look up a
test's names, and a small HTTP API that starts a test and returns those resolvers with their
country and network. Tests live in memory for five minutes; nothing is written to disk or logged
but hourly totals.

```
go build -o dnsleak ./cmd/dnsleak
```

DNS records, ports, configuration and the systemd and nginx files: [`deploy/dnsleak/`](deploy/dnsleak/README.md).

## Documentation

The documentation is in the [wiki](https://github.com/dualityvpn/node/wiki):

- [Architecture](https://github.com/dualityvpn/node/wiki/Architecture): how a connection and a backend call go through the node, the source layout
- [Gateway API](https://github.com/dualityvpn/node/wiki/Gateway-API): endpoints, bodies, limits, examples
- [Pairing with the backend](https://github.com/dualityvpn/node/wiki/Pairing-with-the-Backend): registering a node and the calls the backend makes
- [Deploying a node](https://github.com/dualityvpn/node/wiki/Deploying-a-Node): where each file of `deploy/` goes
- [Configuration](https://github.com/dualityvpn/node/wiki/Configuration): the gateway configuration and the template variables
- [Build and tests](https://github.com/dualityvpn/node/wiki/Build-and-Tests)
- [Built on](https://github.com/dualityvpn/node/wiki/Built-On): components and their licences
- [Privacy and security facts](https://github.com/dualityvpn/node/wiki/Privacy-and-Security-Facts): what a node records
- [Xray-core on a node](docs/xray-core.md): the release a node runs, upgrade notes, rollout and rollback
- [Local end-to-end check](scripts/e2e/README.md): a node on loopback against the Xray-core versions of the apps

What counts as a vulnerability and how to report one: [SECURITY.md](.github/SECURITY.md).

## Other repositories

[backend](https://github.com/dualityvpn/backend) (API, accounts, servers) ·
[ios](https://github.com/dualityvpn/ios) (iOS and macOS) ·
[flutter](https://github.com/dualityvpn/flutter) (Android and Windows) ·
[site](https://github.com/dualityvpn/site) ·
[config](https://github.com/dualityvpn/config) (products, plans, strings)

## Licence

[GPL-3.0](LICENSE).

Copyright (C) 2026 Duality VPN. The source files are marked `GPL-3.0-only`. The licence covers the
code and the configuration files. The Duality VPN name and logo are not licensed under it.
