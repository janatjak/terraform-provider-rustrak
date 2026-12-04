locals {
  # Who is in which group: the same map can feed the identity provider.
  # Email addresses in lower case, as Rustrak stores them.
  people = {
    "alice@example.com" = ["shop-admin"]
    "bob@example.com"   = ["shop-developer"]
    "eve@example.com"   = ["shop-admin", "shop-developer"]
  }

  # What each group gets in Rustrak: one role on some projects.
  groups = {
    "shop-admin"     = { role = "project-admin", projects = ["shop-web", "shop-api"] }
    "shop-developer" = { role = "developer", projects = ["shop-web", "shop-api"] }
  }
}

resource "rustrak_project" "this" {
  for_each = toset(["shop-web", "shop-api"])

  name = each.key
  slug = each.key
}

resource "rustrak_role" "this" {
  for_each = {
    "project-admin" = [
      { resource = "issues", action = "read" },
      { resource = "issues", action = "update" },
      { resource = "issues", action = "delete" },
      { resource = "alert-rules", action = "read" },
      { resource = "alert-rules", action = "update" },
      { resource = "project", action = "update" },
    ]
    "developer" = [
      { resource = "issues", action = "read" },
      { resource = "issues", action = "update" },
      { resource = "logs", action = "read" },
      { resource = "performance", action = "read" },
    ]
  }

  name        = each.key
  permissions = each.value
}

data "rustrak_team_members" "all" {}

locals {
  # People who have signed in at least once: Rustrak creates the account then.
  user_ids = { for member in data.rustrak_team_members.all.members : member.email => member.id }

  # One membership per person and project, with every role their groups give
  # there. Two resources for the same person and project would overwrite
  # each other.
  memberships = {
    for pair in distinct(flatten([
      for email, groups in local.people : [
        for group in groups : [
          for project in local.groups[group].projects : { email = email, project = project }
        ]
      ]
    ])) : "${pair.email}/${pair.project}" => pair
    if contains(keys(local.user_ids), pair.email)
  }
}

resource "rustrak_project_member" "this" {
  for_each = local.memberships

  project_id = rustrak_project.this[each.value.project].id
  user_id    = local.user_ids[each.value.email]
  role_ids = toset([
    for group in local.people[each.value.email] : rustrak_role.this[local.groups[group].role].id
    if contains(local.groups[group].projects, each.value.project)
  ])
}
