output "address" {
  description = "Reserved IPv4 address of the node: the A record of the domain points here."
  value       = digitalocean_reserved_ip.node.ip_address
}

output "api_base_url" {
  description = "Base URL of the gateway API; the user is \"admin\". Append /health or /api/v1/..."
  value       = "https://${var.domain}/${random_uuid.http_api_path.result}"
}

output "api_password" {
  description = "Password of the gateway API (terraform output -raw api_password)."
  value       = random_password.basic_auth_password.result
  sensitive   = true
}

output "ws_path" {
  description = "WebSocket path of the Trojan tunnel, for client configurations."
  value       = "/${random_uuid.ws_path.result}"
}
