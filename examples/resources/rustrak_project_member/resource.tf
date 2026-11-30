data "rustrak_team_member" "jane" {
  email = "jane@example.com"
}

# Jane is a developer on the API project.
resource "rustrak_project_member" "api_jane" {
  project_id = rustrak_project.api.id
  user_id    = data.rustrak_team_member.jane.id
  role_ids   = [rustrak_role.developer.id]
}
