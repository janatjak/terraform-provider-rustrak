locals {
  # Who is in which group: the same map can feed the identity provider.
  # Email addresses as Rustrak stores them: the letters A to Z in lower case,
  # any other letter as the existing account spells it.
  people = {
    "alice@example.com" = ["shop-admin"]
    "bob@example.com"   = ["shop-developer"]
    "eve@example.com"   = ["shop-admin", "shop-developer"]
  }

  # Who owns the whole instance. Everyone else is a member and holds what
  # their roles give.
  owners = ["alice@example.com"]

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

# Everyone in the map gets an account before their first sign-in. With
# OIDC_AUTO_PROVISION off, nobody else can sign in.
resource "rustrak_team_member" "this" {
  for_each = local.people

  email = each.key
  role  = contains(local.owners, each.key) ? "admin" : "member"
}

# People who signed in before their accounts were managed here already have
# one: take it over instead of creating it again. Accounts from older Rustrak
# versions may spell an address with capitals, so the comparison ignores case,
# and the import ID is the address as the map spells it.
data "rustrak_team_members" "all" {}

import {
  for_each = toset([
    for email in keys(local.people) : email
    if contains([for member in data.rustrak_team_members.all.members : lower(member.email)], lower(email))
  ])

  to = rustrak_team_member.this[each.key]
  id = each.key
}

locals {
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
  }
}

resource "rustrak_project_member" "this" {
  for_each = local.memberships

  project_id = rustrak_project.this[each.value.project].id
  user_id    = rustrak_team_member.this[each.value.email].id
  role_ids = toset([
    for group in local.people[each.value.email] : rustrak_role.this[local.groups[group].role].id
    if contains(local.groups[group].projects, each.value.project)
  ])
}
