# DNS leak test service

`cmd/dnsleak` is the server side of the site's DNS leak test (`/<locale>/tools/dns-leak-test`). One
binary, on one server:

- an authoritative name server for a delegated zone (`leak.<domain>`), UDP and TCP port 53;
- an HTTP API on `127.0.0.1:8053`, behind nginx with TLS as `leak-api.<domain>`.

## How a test runs

1. The page calls `POST https://leak-api.<domain>/v1/tests`. The service makes a random 64-bit id and
   answers with names to look up: `p0.<id>.leak.<domain>` … `p5.<id>.leak.<domain>`.
2. The browser requests each name. Its operating system, or the browser itself when it uses DNS over
   HTTPS, asks a recursive resolver, which asks this server. The server notes the resolver's address
   under the id and answers NODATA (the names have no records), so the browser connects nowhere.
3. The page calls `GET https://leak-api.<domain>/v1/tests/<id>` and shows each resolver with its
   country and network (ASN) from the DB-IP Lite databases.

What is kept: per test, the addresses of the resolvers that asked (at most 32), in memory, for five
minutes (`tests.ttl`). The API does not read the visitor's address, the service writes nothing to
disk, and its log holds only its start, its stop and hourly totals (tests started, lookups counted,
tests held). nginx keeps no access log for the API; its rate limit holds addresses in memory only.
Names that no test started are answered but not noted.

### API

| Request | Answer |
| --- | --- |
| `POST /v1/tests` | `201 {"id", "hosts": [..], "expires_in": 300}`; `503` when `tests.max_active` tests are held |
| `GET /v1/tests/{id}` | `200 {"resolvers": [{"ip", "country", "asn", "organization"}]}` (fields absent when unknown); `404` for an unknown or expired id |
| `GET /healthz` | `204` |

Errors are `{"code", "message"}`, as in the gateway. Answers carry `Cache-Control: no-store` and,
for an origin in `http.allowed_origins`, `Access-Control-Allow-Origin`. Both requests are CORS
simple requests: there is no preflight.

## Deploying

The server can be any small Linux machine with a public IPv4 address; it does not need to be a VPN
node, and is better kept apart from one (the zone's records then do not point at a node). Below,
`<domain>` is the site's domain (`dualityvpn.io`) and `<ip>` the server's public IPv4 address.

### 1. DNS records in the parent zone (Cloudflare)

| Type | Name | Content | Proxy |
| --- | --- | --- | --- |
| A | `ns-leak` | `<ip>` | DNS only (grey) |
| NS | `leak` | `ns-leak.<domain>` | (not proxied) |
| A | `leak-api` | `<ip>` | DNS only (grey) |

The NS record delegates `leak.<domain>` to this server; the name server's own name stays in the
parent zone, so no glue is needed. `leak-api` is DNS only so that certbot issues its certificate
on the server and the API sees no proxy in between.

Check once the service runs:

```
dig +short NS leak.<domain>                 # ns-leak.<domain>.
dig @<ip> leak.<domain> SOA +norec          # status: NOERROR, flags: aa
dig p0.0123456789abcdef.leak.<domain> A     # status: NOERROR, no answer, SOA in authority
```

### 2. Ports

Open in the server's firewall (and the provider's, if it has one):

- `53/udp` and `53/tcp`: the name server, from anywhere;
- `80/tcp`: certbot's HTTP challenge and the redirect to HTTPS;
- `443/tcp`: the API.

Ubuntu's systemd-resolved listens on `127.0.0.53:53`; `dns.listen` is therefore the public address
(`<ip>:53`), not `:53`.

### 3. Files

```
go build -o dnsleak ./cmd/dnsleak            # GOOS=linux GOARCH=amd64 from another machine

sudo useradd --system --no-create-home --shell /usr/sbin/nologin dnsleak
sudo install -d -o root -g dnsleak -m 0750 /opt/dnsleak /opt/dnsleak/config /opt/dnsleak/geoip
sudo install -o root -g dnsleak -m 0750 dnsleak /opt/dnsleak/dnsleak
sudo install -o root -g dnsleak -m 0640 deploy/dnsleak/dnsleak.yaml /opt/dnsleak/config/dnsleak.yaml
sudo install -m 0644 deploy/dnsleak/dnsleak.service /etc/systemd/system/dnsleak.service
```

In `/opt/dnsleak/config/dnsleak.yaml`, replace `${domain}` and `${public_ipv4}`, and list in
`http.allowed_origins` every origin the test page is served from (the site, and its mirrors when
they serve the page). The configuration holds no secret.

The country and ASN databases are the ones the backend uses (`deps/downloads.lock` of
[backend](https://github.com/dualityvpn/backend)): DB-IP Lite, CC BY 4.0. Put them in
`/opt/dnsleak/geoip/` and check them against the SHA-256 in that file:

```
cd /opt/dnsleak/geoip
sudo curl -fLO https://github.com/dualityvpn/artifacts/releases/download/geoip-2026-12/dbip-country-lite.mmdb
sudo curl -fLO https://github.com/dualityvpn/artifacts/releases/download/geoip-2026-12/dbip-asn-lite.mmdb
sha256sum dbip-*.mmdb
```

Without them (empty paths in `geoip`) the test shows addresses only. The licence asks for the
attribution "IP Geolocation by DB-IP", which the test page shows next to the results. A new month's
files take effect on a restart.

### 4. nginx and the certificate

```
sudo mkdir -p /var/www/leak-api.<domain>/html
sudo certbot certonly --webroot -w /var/www/leak-api.<domain>/html -d leak-api.<domain>
```

(On a server without nginx yet, `certbot certonly --standalone -d leak-api.<domain>` before nginx
starts.) Then put `deploy/dnsleak/dnsleak-nginx.conf`, with `${domain}` replaced, in
`/etc/nginx/sites-enabled/`, and `sudo nginx -t && sudo systemctl reload nginx`.

### 5. Start

```
sudo systemctl daemon-reload
sudo systemctl enable --now dnsleak
curl -si https://leak-api.<domain>/healthz            # 204
journalctl -u dnsleak -n 5
```

### 6. The site

Build the site with `NEXT_PUBLIC_DNS_LEAK_API_URL=https://leak-api.<domain>` (a GitHub Actions
variable of the site repository, read by its deploy workflow). Without it the page is not built:
its address answers 404, and the sitemap and the links to it leave it out.

## Updating and removing

A new binary: build, `install` over `/opt/dnsleak/dnsleak`, `sudo systemctl restart dnsleak`. Tests in
progress are lost, which a visitor sees as "run again".

To remove the test: unset the site variable and deploy the site, then
`sudo systemctl disable --now dnsleak`, remove the nginx file and the three DNS records.
