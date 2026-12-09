terraform {
  required_providers {
    rustrak = {
      source  = "janatjak/rustrak"
      version = "~> 0.2"
    }
  }
}

# The endpoint and token can also come from the RUSTRAK_ENDPOINT and
# RUSTRAK_TOKEN environment variables.
provider "rustrak" {
  endpoint = "https://rustrak.example.com"
  token    = var.rustrak_token
}

variable "rustrak_token" {
  type      = string
  sensitive = true
}
