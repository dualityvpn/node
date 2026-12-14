# Security

This file covers the code and configuration of this repository: the gateway, the files under
`deploy/` and the example under `examples/`. The apps, the backend and the site have their own
repositories and their own reports.

## In scope

- The gateway (`cmd/gateway`, `internal/`): its HTTP API on the Unix socket
  `/run/vpn-node/gateway.sock` behind nginx basic authentication, the validation of request bodies
  (`internal/gateway/users.go`), the client list it writes into the Xray configuration file
  (`internal/xray/clients.go`), the order in which it changes the file and the running Xray and
  undoes the first step when the second fails, and the restart through the systemd path unit
  (`internal/gateway/system.go`).
- The sandbox of the gateway in `deploy/systemd/vpn-node.service`: its own user, an empty
  capability set, a read-only file system except `/usr/local/etc/xray` and `/run/vpn-node`.
- The published configuration: `deploy/nginx/`, `deploy/xray/config.json`, `deploy/systemd/`,
  `deploy/sysctl/`, `deploy/certbot/`.
- The example deployment in `examples/digitalocean/`.

## What counts as a vulnerability here

Examples of what to report, shown on a node you built from this repository:

- reaching the gateway API, or the Xray API behind it, from the network without the basic
  authentication password;
- reaching the node's own services or other private addresses through the tunnel, past the
  `routing` rules of `deploy/xray/config.json`;
- leaving the gateway's systemd sandbox, or making the gateway write outside the two directories
  it may write to;
- making the gateway write an Xray configuration it should refuse: a request body that gets past
  the checks in `users.go` and changes anything other than one client entry of the Trojan inbound,
  or leaves a file Xray will not start with;
- a request that leaves the configuration file and the running Xray disagreeing about which users
  exist;
- reading another user's connection password, or connecting as another user;
- making the byte counters of a user count less than the user sent, or charge one user's traffic
  to another;
- a log line, on the node, that records an address a user connects from or to, or a DNS query,
  despite the settings listed in
  [Privacy and security facts](https://github.com/dualityvpn/node/wiki/Privacy-and-Security-Facts).

## Known limits

These are how the code and configuration work today. Please do not report them as findings.

- **The gateway has no authentication of its own.** Access control is the socket's file mode
  (660, group `vpn-node`, which nginx's user joins) plus one HTTP basic authentication account in
  nginx on a path that differs per server. nginx has no rate limit on that path. Anyone with the
  password, or any local process in the `vpn-node` group, has the whole API, including restarting
  Xray and nginx and resetting every counter.
- **The Xray API has no authentication.** It listens on `127.0.0.1:5009`, unencrypted
  (`deploy/xray/config.json`: `api`; `internal/xray/api.go`). Any process on the server that can
  open a TCP connection to the loopback interface can add and remove users and read and reset
  counters without going through the gateway.
- **Connection passwords are stored in plain text** in the Xray configuration file, mode 640,
  owner `vpn-node`, group `xray`. The gateway also holds them in memory. The password is checked
  for length only (1 to 256 bytes); it is written with a JSON encoder, not by string templating.
- **Revoking a user does not close the user's open connections.** `DELETE /api/v1/users/`
  removes the user from the file and calls Xray's `RemoveUserOperation`
  (`internal/gateway/users.go`: `removeUser`; `internal/xray/api.go`: `RemoveUser`). Xray deletes
  the password from the table it checks when a Trojan connection starts; a connection that was
  already accepted is not checked again, and nothing in the gateway closes it. It keeps working
  until it is closed by the client, by a timeout, or by a restart of Xray
  (`POST /api/v1/system/restart`). The same holds for a multiplexed (mux) connection: the streams
  the client opens inside it after the revocation go through. New connections are refused at once.
  This is how Xray-core's Trojan inbound and mux server work (`proxy/trojan`, `common/mux`); the
  gateway adds nothing to it.
- **Traffic timing.** The backend reads the counters with `reset=true` every few seconds, so it can
  tell when a user was sending traffic, though not where to.
- **DNS** of the names users connect to goes through the resolver configured on the server, by
  default the hosting provider's. Xray does not log the queries; the resolver may.
- **Sniffing.** Xray reads the first bytes of a connection to tell its protocol and host name, to
  pick a routing rule (`sniffing` with `routeOnly`). Nothing is written.
- **Xray's error log** is on at level `error`; where it goes depends on how Xray is run.
- **The example deployment** has not been run end to end. Its Terraform state, the droplet's user
  data (`/var/lib/cloud/instance/`) and the droplet metadata hold the API password; the Xray
  installer it runs takes the latest Xray release, not a pinned one.

## Out of scope

- The operator's servers, domains and accounts, and the live Duality VPN service. Do not test
  against them; build a node from this repository and test that.
- Denial of service by traffic volume or by opening many connections.
- Vulnerabilities in Xray-core, nginx, systemd or Go themselves. Report those upstream:
  [Xray-core](https://github.com/XTLS/Xray-core/security),
  [nginx](https://nginx.org/en/security_advisories.html),
  [systemd](https://github.com/systemd/systemd/security),
  [Go](https://go.dev/doc/security/policy). If this repository uses one of them in a way that
  makes a known upstream issue reachable, that is in scope here.
- The parts that are not published: the list of servers and the tooling that creates them.

## How to report

Report privately: open the **Security** tab of this repository and choose **Report a
vulnerability**. Do not open a public issue.

Include:

- the commit of this repository you tested;
- the file, endpoint or unit involved;
- the steps to reproduce on your own node, and what you had at the start (the basic
  authentication password, a shell on the server, a valid connection password, or nothing);
- what an attacker gains.

Reports are read by the maintainer. There is no fixed response time and no bug bounty.
