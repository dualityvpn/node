# Xray-core on a node

A node runs two things built from Xray-core:

- the **Xray server**, installed from an Xray-core release (`xray_version` in
  `examples/digitalocean/variables.tf`, or by hand with the upstream installer's `--version`);
- the **gateway**, which links the Xray-core Go module (`go.mod`) for the types of the gRPC API it
  calls: `HandlerService.AlterInbound` with `AddUserOperation` and `RemoveUserOperation`, and
  `StatsService.QueryStats`.

Both stay on the same release. `scripts/e2e/run.sh` checks that release against the Xray-core
versions the apps ship before it goes to a node.

| | Version |
|---|---|
| Xray server and Go module | **v26.11.9** (module `v1.260327.1-0.20261109052709-676eaf66f8f0`) |
| Go | 1.27 or newer (the release's `go.mod`) |
| Apps, checked against it | iOS and macOS `v1.250831.0` (25.8.31), Android `v1.260206.0` (26.2.6) |

Xray-core publishes `v1.YYMMDD.N` module tags only for some releases (the last is
`v1.260327.0`), so a later release is pinned by the pseudo-version of its tagged commit.

## Upgrade to v26.11.9

From v24.12.31 (the earlier pin of the gateway; servers installed before this change got
whichever release was latest on the day they were built: check with `xray version`).

### What changes for a node

Versions in brackets are the first release, stable or pre-release, with the change.

| Change (release) | Effect here | Done |
|---|---|---|
| WebSocket and HTTPUpgrade servers trust `X-Forwarded-For` only from `sockopt.trustedXForwardedFor` (25.12.1, required from 26.6.22) | nginx does not send the header, so nothing changes; Xray would log a warning if it got one | nothing |
| Freedom drops private and loopback destinations for Trojan, VLESS and other proxy inbounds by default (26.4.15) | the same as the routing rules of `deploy/xray/config.json` | nothing |
| Listeners no longer use MPTCP by default (26.10.31) | smaller attack surface | nothing |
| Routing: `type` of a rule and `domainMatcher` are no longer read (25.8.29) | `"type": "field"` is ignored; the configuration loads (`xray run -test`) | kept for older servers |
| Start-up warnings that Trojan without flow and the WebSocket transport are deprecated (26.x) | warnings only; both work | see "Later" |
| `HandlerService` and `StatsService`: calls and messages the gateway uses are unchanged; the error texts the gateway matches ("already exists", "not found") are unchanged | none | checked by `scripts/e2e` |
| New in `StatsService`: `GetUsersStats`, `GetAllOnlineUsers`, online IP lists (with `policy.levels.N.statsUserOnline`) (26.1.13, 26.4.13) | not used yet | — |
| Go 1.27 needed to build the module (26.9.9) | `go.mod` already asks for 1.27.5 | — |

### What changes for the apps (not on the node)

The apps keep their own Xray-core; the server upgrade does not touch them. For when they move:

- `tlsSettings.allowInsecure` is replaced by `pinnedPeerCertSha256` (26.1.31; turned off from
  2026-06-01). The backend
  sends `"allowInsecure": false`, which 26.2.6 accepts; a self-signed node needs
  `pinnedPeerCertSha256` instead.
- `wsSettings.headers.Host` is deprecated in favour of `wsSettings.host`; the backend sends both,
  which gives a warning only.
- With no `fingerprint`, 25.8.31 and 26.2.6 send the ClientHello of Go's `crypto/tls`; from
  26.11.9 the default is a current Chrome.
- From 26.7.11 a VLESS or Trojan outbound without TLS or REALITY to a public address is refused.
  The backend's outbound always has TLS.

## Readiness for later changes

- **uTLS `fingerprint` in the outbound**: 25.8.31 and 26.2.6 clients connect through the node and
  through a CDN-style edge with `"fingerprint": "firefox"` and `"safari"`, and the ClientHello
  differs for each (`scripts/e2e`, `FINGERPRINTS`). The value must come from the backend's
  configuration, not from code.
- **VLESS with XHTTP and REALITY**: all three cores have them. Option names of XHTTP changed
  between 25.8.31 and 26.x (`session*` → `sessionID*` in 26.6.22, default `maxConnections`), so a new
  inbound should use options all the app cores read, and be added to `scripts/e2e` first. A
  REALITY inbound must not set `minClientVer` above the oldest app core. The gateway keeps other
  inbounds of the configuration file as they are (`TestClientFileKeepsOtherInbounds`); it adds
  and removes users of the Trojan inbound only. REALITY keys, short ids, target and server names,
  XHTTP paths and node names are per-node configuration, not values in this repository.
- **Finalmask** (from 26.1.31) takes over Freedom's `fragment` and `noises`. The Android core
  (26.2.6) has an early version and the iOS core (25.8.31) none, so it waits until the apps move.

## Rollout, one node at a time

Do one node, watch it for a day, then the rest in small groups. On each node:

1. **Record what runs**, for the rollback:

   ```
   xray version | head -1
   cp /opt/vpn-node/vpn-node /opt/vpn-node/vpn-node.previous
   cp /usr/local/etc/xray/config.json /root/xray-config.json.previous
   ```

2. **Install the Xray release.** The installer keeps the configuration and the service user:

   ```
   bash -c "$(curl -fsSL https://raw.githubusercontent.com/XTLS/Xray-install/<pinned commit>/install-release.sh)" @ install -u xray --version v26.11.9
   xray run -test -c /usr/local/etc/xray/config.json
   ```

3. **Restart Xray** at a quiet hour. Open tunnels drop and the apps reconnect:
   `systemctl restart xray`.

4. **Replace the gateway** with one built from this commit (`go build -trimpath -o vpn-node
   ./cmd/gateway`) and `systemctl restart vpn-node`. The gateway and Xray speak the same API
   before and after, so the order of steps 2 to 4 does not matter.

5. **Check**:
   - `systemctl status xray vpn-node nginx`;
   - `GET /health` and `GET /api/v1/stats/combined` through the API path;
   - add and remove a test user through the API, and connect once with an app;
   - in the backend, the node's per-user counters keep growing.

### Rollback

```
bash -c "$(curl -fsSL https://raw.githubusercontent.com/XTLS/Xray-install/<pinned commit>/install-release.sh)" @ install -u xray --version <version from step 1>
cp /opt/vpn-node/vpn-node.previous /opt/vpn-node/vpn-node
systemctl restart xray vpn-node
```

The configuration file has the same format before and after, so users added under the new
release work under the old one; restore `/root/xray-config.json.previous` only if the file itself
went wrong.
