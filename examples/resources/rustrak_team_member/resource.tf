# Ada signs in through single sign-on. Her account exists before her first
# sign-in, so she has her roles from the start.
resource "rustrak_team_member" "ada" {
  email = "ada@example.com"
}

resource "rustrak_project_member" "ada_storefront" {
  project_id = rustrak_project.storefront.id
  user_id    = rustrak_team_member.ada.id
  role_ids   = [rustrak_role.developer.id]
}
