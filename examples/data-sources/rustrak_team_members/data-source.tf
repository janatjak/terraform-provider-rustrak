data "rustrak_team_members" "all" {}

# User IDs by email address. Someone without an account yet is not listed.
locals {
  user_ids = { for member in data.rustrak_team_members.all.members : member.email => member.id }
}
