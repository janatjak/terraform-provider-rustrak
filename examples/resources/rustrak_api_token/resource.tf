# A token for CI that uploads releases and source maps of one project and
# nothing else.
resource "rustrak_api_token" "ci" {
  description = "CI uploads for the API"
  project_ids = [rustrak_project.api.id]

  permissions = [
    { resource = "releases", action = "create" },
    { resource = "source-maps", action = "create" },
  ]
}

# Hand the value to CI without printing it.
output "ci_token" {
  value     = rustrak_api_token.ci.token
  sensitive = true
}
