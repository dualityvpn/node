# Example: one node on DigitalOcean

Terraform for one DigitalOcean droplet that boots into a VPN node, and an Ansible playbook
for the accounts and SSH of the server afterwards.

**Status.** This example is derived from the Terraform, cloud-init and Ansible the operator deploys
its own servers with, reduced to one droplet and stripped of the operator's accounts, domains and
backend. What was checked: `terraform validate` and `terraform fmt -check` pass; the cloud-init it
renders is valid YAML, its shell commands parse, and every file it writes is byte-identical to the
file in `deploy/` with the three values filled in; the commands of the gateway build step were run
on a workstation against a local copy of the repository, not on Ubuntu and without the toolchain
download; `ansible-playbook --syntax-check` passes with ansible-core and `ansible.posix`. What was
not done: nobody has run this example end to end against DigitalOcean; `terraform plan` and `apply`,
cloud-init on a real droplet, the certificate request and the playbook against a server have not
been run. Report what fails.

## What it creates

| Resource | What it is |
|---|---|
| `digitalocean_reserved_ip.node` | one reserved IPv4 address; the domain points here |
| `digitalocean_droplet.node` | one droplet of the size you choose, Ubuntu 24.04, no backups, no monitoring agent, no IPv6 |
| `digitalocean_reserved_ip_assignment.node` | the address assigned to the droplet |
| `digitalocean_firewall.node` | inbound TCP 22, 80, 443; all outbound |
| `random_uuid`, `random_password` | the tunnel path, the API path and the API password of the node |

Cost: one droplet at the price of its size, billed while it exists, whether it is used or not.
`terraform.tfvars.example` uses `s-1vcpu-1gb` (1 vCPU, 1 GB of memory). A reserved IP is free while
it is assigned to a droplet; DigitalOcean bills it while it is not, for example between the two
`apply` steps below if you stop there. Prices are on DigitalOcean's pricing page.

At the first boot, cloud-init on the droplet:

1. installs nginx, certbot, Git and Go from Ubuntu, and upgrades the system;
2. writes the files of [`deploy/`](../../deploy) with the domain and the two paths filled in, and
   the SSH drop-in of the Ansible role `ssh` (keys only);
3. creates the `vpn-node` and `xray` system users and a throwaway certificate for the default
   server;
4. starts nginx on HTTP, gets a Let's Encrypt certificate for the domain (webroot, retried for
   about five minutes), then switches to the HTTPS site;
5. writes the API password to `/etc/nginx/.htpasswd` (user `admin`);
6. installs Xray with the upstream installer, pinned to a commit of
   [XTLS/Xray-install](https://github.com/XTLS/Xray-install); the installer takes the latest Xray
   release;
7. builds the gateway from this repository at `node_ref` (see below) into `/opt/vpn-node/`;
8. starts `xray`, `vpn-node` and `vpn-node-restart.path`. Certificate renewal runs from the
   `certbot.timer` of the Ubuntu package, and `deploy/certbot/reload-services.sh` reloads nginx
   after a renewal.

The files are read from `../../deploy/` when Terraform runs, so this directory works inside a
checkout of the whole repository, not on its own.

### The gateway binary

This repository publishes no release binaries. The server builds the gateway itself: it fetches
`node_repository` at `node_ref` (a tag or a full commit hash), and the Go command downloads the
toolchain named in `go_toolchain` and checks it, and the modules, against the Go checksum database
and `go.sum`. The build needs a few hundred megabytes of memory and adds a few minutes to the
first boot. Use the ref your checkout is at (`git rev-parse HEAD`), so that the binary and the
`deploy/` files come from the same commit.

## Prerequisites

- Terraform 1.5 or newer.
- A DigitalOcean API token with write access, in the environment:
  `export DIGITALOCEAN_TOKEN=...`. It is not written to any file of this example.
- An SSH key added to your DigitalOcean account; its ID or fingerprint goes to `ssh_keys`.
- A domain whose DNS you control, for one A record.
- For the playbook: the `ansible` package, or `ansible-core` 2.15 or newer with the `ansible.posix`
  collection (`ansible/requirements.yml`); or `uvx` to run it without installing.

## Deploy

```
cd examples/digitalocean
cp terraform.tfvars.example terraform.tfvars    # fill in region, size, ssh_keys, domain, node_ref
terraform init

# 1. The address first
terraform apply -target=digitalocean_reserved_ip.node
terraform output -raw address

# 2. Point the domain at it: an A record from your DNS provider, then wait until it resolves
dig +short node1.example.com

# 3. Everything else; the droplet boots and provisions itself
terraform apply
```

Step 1 exists because the droplet asks Let's Encrypt for a certificate as it boots; that only
works when the domain already points to the address. Terraform warns that `-target` is for
exceptional cases; the second `apply` brings the state in line.

The first boot takes several minutes (system upgrade, Go toolchain, build). To wait for it:

```
ssh root@$(terraform output -raw address) cloud-init status --wait
```

The state is local (`terraform.tfstate`) and holds the API password; keep it private. The user
data holds the password too: on the droplet it stays in `/var/lib/cloud/instance/` (readable by
root) and in the droplet metadata, which users of the tunnel cannot reach (`deploy/xray/config.json`
sends `169.254.0.0/16` to a blackhole).

## Check the node

```
# The gateway answers through nginx with the API password
curl -u "admin:$(terraform output -raw api_password)" "$(terraform output -raw api_base_url)/health"
# {"status":"healthy"}

# SSH offers keys only (no login is attempted)
ssh -o PreferredAuthentications=none -o PubkeyAuthentication=no \
    root@$(terraform output -raw address)
# Permission denied (publickey)            keys only
# Permission denied (publickey,password)   the password is still accepted
```

On the server: `systemctl status vpn-node xray nginx`, `journalctl -u vpn-node`, and
`/var/log/cloud-init-output.log` for the first boot.

If the domain did not resolve in time, nginx stays on HTTP and answers `Certificate Pending`.
Once the A record is in place, on the server (with your domain):

```
certbot certonly --webroot -w /var/www/node1.example.com/html -d node1.example.com \
        --agree-tos --non-interactive --register-unsafely-without-email
rm /etc/nginx/conf.d/node1.example.com-http.conf
cp /opt/vpn-node/nginx-https.conf /etc/nginx/conf.d/node1.example.com.conf
nginx -t && systemctl reload nginx
```

To grant and revoke access and read the counters, see
[Gateway API](https://github.com/dualityvpn/node/wiki/Gateway-API) in the wiki; `api_base_url` is
`https://DOMAIN/API_PATH` there. To register the node with the Duality VPN backend, see
[Pairing with the backend](https://github.com/dualityvpn/node/wiki/Pairing-with-the-Backend). A client connects with Trojan over WebSocket and TLS to the domain on port 443, path
`terraform output -raw ws_path`.

## Accounts and SSH with Ansible

`ansible/playbook.yml` runs two roles on the node:

- `users`: creates each account of `admin_users` with a home directory, adds its public key to
  `authorized_keys` and gives it `sudo` without a password;
- `ssh`: stops if root has no authorized key, writes `/etc/ssh/sshd_config.d/00-keys-only.conf`
  (no password, no keyboard-interactive, root by key only) after checking it with `sshd -t`,
  reloads sshd and checks the effective setting with `sshd -T`.

```
cd ansible
cp inventory.example.yml inventory.yml    # the address, your account names and public keys
ansible-playbook -i inventory.yml playbook.yml
# or, without installing Ansible:
uvx --from ansible ansible-playbook -i inventory.yml playbook.yml
```

The droplet already has the SSH drop-in from its first boot; the playbook keeps it in place and is
what you run on a server that was not built from this example.

## Destroy

```
terraform destroy
```

This deletes the droplet, the reserved IP and the firewall. Delete the A record at your DNS
provider yourself. The certificate expires on its own.

## What the operator's servers have that this example does not

- They register themselves with the backend at the first boot, with a key that the
  backend issues. Here, give the outputs (`address`, `api_base_url`, `api_password`, `ws_path`)
  to your own backend.
- The gateway binary comes from a release of the operator's private repository.
- DNS records, several hosting providers and a shared Terraform state are managed by the
  operator's private Terraform.
