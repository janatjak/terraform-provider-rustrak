---
page_title: "Members who sign in through single sign-on"
subcategory: ""
description: |-
  Create the accounts of people who sign in through your identity provider before their first sign-in, and give them roles on projects by the groups they belong to.
---

# Members who sign in through single sign-on

For people who sign in to Rustrak through your identity provider (OpenID Connect), the configuration creates their accounts before their first sign-in and gives them roles on projects by the groups they belong to. The same groups can grant access in your other systems.

## Rustrak server settings

| Setting | Value | Why |
| --- | --- | --- |
| `CREATE_SUPERUSER` | the first owner | Rustrak treats the first account as primary: it can never be deleted and stays an owner. Without this setting, the primary account would be whichever one the configuration happens to create first. |
| `OIDC_AUTO_PROVISION` | `false`, the default | Only people who have an account can sign in, so the configuration decides who may. With `true`, anyone your identity provider lets through gets an account at their first sign-in, without a role. |
| `OIDC_DISABLE_PASSWORD_LOGIN` | `true` | Single sign-on becomes the only way in. The first account, created by `CREATE_SUPERUSER`, keeps its password for when the identity provider is down. |
| `OIDC_ALLOWED_DOMAINS` | your domains | Optional: refuses addresses of other domains. |
| `OIDC_GROUP_ROLES` | not set | At every sign-in, Rustrak would remove the user's assignments of the roles it names, on every project, including those the configuration gives. |
| `OIDC_ADMIN_GROUPS` | not set | At every sign-in, Rustrak would set the user's instance role from their groups, over the `role` the configuration gives. |

Rustrak links an account created ahead only when the identity provider says its email is verified (`email_verified: true` in the ID token), whatever `OIDC_REQUIRE_EMAIL_VERIFIED` says: check that your provider sends the claim, or nobody can sign in. The first sign-in with that verified email links the account to the provider's `sub` claim. Never change what the provider sends as `sub` afterwards: Rustrak then refuses the person, because their account belongs to the identity it was linked to.

## Accounts and roles from the configuration

One map says who is in which group, another what each group gets in Rustrak. `rustrak_team_member` creates an account for everyone in the first map. People who signed in before their accounts were managed here already have one, so the `import` block takes it over instead.

Write each address as Rustrak stores it. Rustrak lower-cases only the letters A to Z and keeps every other letter as it came, so an existing account `Žofie@example.com` must be written that way: `žofie@example.com` makes its import fail.

An imported account gets the `role` the configuration gives, and the default is `member`: list every owner of the instance in `owners`, or the apply takes the owner role away from them. The first owner, created by `CREATE_SUPERUSER`, cannot lose it, so leaving them out makes the apply fail.

```terraform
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
```

Each person gets one `rustrak_project_member` per project, holding every role their groups give there: the resource owns all of a person's roles on its project.

## When changes take effect

- **Someone new:** add them to the map and apply. Their account and roles exist before they first sign in.
- **Someone leaves a group:** the next apply takes the roles away. Rustrak works out what a session or an API token may do on every request, from the roles its user holds at that moment, so open sessions and the person's API tokens lose that access at once.
- **Someone leaves:** remove them from the map. The apply deletes their account, and with it the API tokens they created. Disable them in the identity provider as well: that stops their sign-ins before the next apply.

The provider's token can neither change its own user's project roles nor delete its own account, and an apply that lowers its own instance role takes its rights away midway. Use the bootstrap token, or a token of an account that is not in the map. Only a token with every permission on the whole instance, such as the bootstrap token, can create an account with `role = "admin"`.
