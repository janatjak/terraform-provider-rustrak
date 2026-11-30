# Developers see a project's issues and logs and can triage issues.
resource "rustrak_role" "developer" {
  name        = "Developer"
  description = "Reads and triages issues, reads logs"

  permissions = [
    { resource = "issues", action = "read" },
    { resource = "issues", action = "update" },
    { resource = "logs", action = "read" },
  ]
}
