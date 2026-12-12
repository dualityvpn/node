terraform {
  required_version = ">= 1.5"

  required_providers {
    digitalocean = {
      source  = "digitalocean/digitalocean"
      version = "~> 2.68"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.7"
    }
  }

  # No backend block: the state stays in terraform.tfstate in this directory. It holds the API
  # password of the node; keep it private.
}

# The token is read from the DIGITALOCEAN_TOKEN environment variable.
provider "digitalocean" {}
