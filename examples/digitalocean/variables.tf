variable "name" {
  description = "Name of the droplet, the reserved IP and the firewall in your DigitalOcean account."
  type        = string
  default     = "vpn-node"
}

variable "region" {
  description = "DigitalOcean region slug, for example \"fra1\" (doctl compute region list)."
  type        = string
}

variable "size" {
  description = "Droplet size slug, for example \"s-1vcpu-1gb\" (doctl compute size list)."
  type        = string
}

variable "image" {
  description = "Droplet image. The cloud-init of this example is written for Ubuntu 24.04 LTS."
  type        = string
  default     = "ubuntu-24-04-x64"
}

variable "ssh_keys" {
  description = "IDs or fingerprints of SSH keys already added to your DigitalOcean account; they are installed for root (doctl compute ssh-key list)."
  type        = list(string)

  validation {
    condition     = length(var.ssh_keys) > 0
    error_message = "At least one SSH key is needed: the server accepts keys only."
  }
}

variable "domain" {
  description = "Host name the node serves, for example \"node1.example.com\". Its A record must point to the reserved IP before the droplet boots (see README.md)."
  type        = string
}

variable "acme_email" {
  description = "E-mail address given to Let's Encrypt for expiry notices. Empty: the certificate is requested without one."
  type        = string
  default     = ""
}

variable "node_ref" {
  description = "Tag or full commit hash of the node repository to build the gateway from. Use the one your deploy/ files come from (git rev-parse HEAD)."
  type        = string
}

variable "node_repository" {
  description = "Git URL of the node repository the server clones to build the gateway."
  type        = string
  default     = "https://github.com/dualityvpn/node"
}

variable "xray_version" {
  description = "Xray-core release the server installs, as tagged in XTLS/Xray-core. Keep it at the release go.mod pins (scripts/e2e checks that pair)."
  type        = string
  default     = "v26.11.9"
}

variable "go_toolchain" {
  description = "Go toolchain the server builds with: at least the go line of go.mod. The go command downloads it and checks it against the Go checksum database."
  type        = string
  default     = "go1.27.5"
}
