# Invite Jane and make her a developer on the API project once she accepts.
# Inviting needs a token that belongs to a user (created in the dashboard).
resource "rustrak_invitation" "jane" {
  email      = "jane@example.com"
  role_id    = rustrak_role.developer.id
  project_id = rustrak_project.api.id
}
