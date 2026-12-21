locals {
  # The published node configuration of this repository. The files are templates; they get the
  # same three values here as on the operator's servers.
  deploy = "${path.module}/../../deploy"
  deploy_vars = {
    domain        = var.domain
    ws_path       = random_uuid.ws_path.result
    http_api_path = random_uuid.http_api_path.result
  }

  # Where each file of deploy/ goes on the server.
  node_files = [
    { path = "/etc/nginx/nginx.conf", source = "nginx/nginx.conf", permissions = "0644" },
    { path = "/etc/nginx/conf.d/${var.domain}-http.conf", source = "nginx/site-http.conf", permissions = "0644" },
    { path = "/opt/vpn-node/nginx-https.conf", source = "nginx/site.conf", permissions = "0644" },
    { path = "/usr/local/etc/xray/config.json", source = "xray/config.json", permissions = "0644" },
    { path = "/opt/vpn-node/config/config.yaml", source = "gateway/config.yaml", permissions = "0644" },
    { path = "/etc/sysctl.d/99-vpn-node.conf", source = "sysctl/99-vpn-node.conf", permissions = "0644" },
    { path = "/etc/systemd/system/vpn-node.service", source = "systemd/vpn-node.service", permissions = "0644" },
    { path = "/etc/systemd/system/vpn-node-restart.path", source = "systemd/vpn-node-restart.path", permissions = "0644" },
    { path = "/etc/systemd/system/vpn-node-restart.service", source = "systemd/vpn-node-restart.service", permissions = "0644" },
    { path = "/etc/letsencrypt/renewal-hooks/deploy/reload-services.sh", source = "certbot/reload-services.sh", permissions = "0755" },
  ]

  write_files = concat(
    [
      # SSH accepts keys only from the first boot: the same file the Ansible role `ssh` writes.
      {
        path        = "/etc/ssh/sshd_config.d/00-keys-only.conf"
        permissions = "0644"
        content     = file("${path.module}/ansible/roles/ssh/files/00-keys-only.conf")
      },
    ],
    [
      for f in local.node_files : {
        path        = f.path
        permissions = f.permissions
        content     = templatefile("${local.deploy}/${f.source}", local.deploy_vars)
      }
    ],
  )

  user_data = templatefile("${path.module}/cloud-init.yaml.tftpl", {
    write_files         = local.write_files
    domain              = var.domain
    basic_auth_password = random_password.basic_auth_password.result
    certbot_contact     = var.acme_email == "" ? "--register-unsafely-without-email" : "--email ${var.acme_email}"
    node_repository     = var.node_repository
    node_ref            = var.node_ref
    go_toolchain        = var.go_toolchain
    xray_version        = var.xray_version
  })
}

# Two random paths and the API password, one set per node.
resource "random_uuid" "ws_path" {}

resource "random_uuid" "http_api_path" {}

resource "random_password" "basic_auth_password" {
  length           = 16
  special          = true
  override_special = "+/="
}

# The address is reserved first, so that the domain can point to it before the droplet boots and
# asks Let's Encrypt for a certificate.
resource "digitalocean_reserved_ip" "node" {
  region = var.region
}

resource "digitalocean_droplet" "node" {
  name       = var.name
  region     = var.region
  size       = var.size
  image      = var.image
  ssh_keys   = var.ssh_keys
  backups    = false
  monitoring = false
  ipv6       = false
  tags       = ["vpn-node"]

  user_data = local.user_data
}

resource "digitalocean_reserved_ip_assignment" "node" {
  ip_address = digitalocean_reserved_ip.node.ip_address
  droplet_id = digitalocean_droplet.node.id
}

# SSH, HTTP for the ACME challenge, HTTPS for users and the gateway API.
resource "digitalocean_firewall" "node" {
  name        = var.name
  droplet_ids = [digitalocean_droplet.node.id]

  dynamic "inbound_rule" {
    for_each = ["22", "80", "443"]
    content {
      protocol         = "tcp"
      port_range       = inbound_rule.value
      source_addresses = ["0.0.0.0/0"]
    }
  }

  outbound_rule {
    protocol              = "tcp"
    port_range            = "1-65535"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  outbound_rule {
    protocol              = "udp"
    port_range            = "1-65535"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }

  outbound_rule {
    protocol              = "icmp"
    destination_addresses = ["0.0.0.0/0", "::/0"]
  }
}
