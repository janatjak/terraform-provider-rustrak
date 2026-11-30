data "rustrak_server" "this" {}

output "rustrak_version" {
  value = data.rustrak_server.this.version
}
