---
page_title: "Members who sign in through single sign-on"
subcategory: ""
description: |-
  Let people sign in through your identity provider and give them roles on projects from the configuration, by the groups they belong to.
---

# Members who sign in through single sign-on

When people sign in to Rustrak through your identity provider (OpenID Connect), Rustrak creates their account on the first sign-in, and the configuration gives them roles on projects by the groups they belong to. The same groups can grant access in your other systems.

## Rustrak server settings

| Setting | Value | Why |
| --- | --- | --- |
| `OIDC_AUTO_PROVISION` | `true` | The first sign-in creates the account. Without it, only people who already have an account, from an invitation, can sign in. |
| `OIDC_DISABLE_PASSWORD_LOGIN` | `true` | Single sign-on becomes the only way in. |
| `OIDC_ALLOWED_DOMAINS` | your domains | Optional: refuses addresses of other domains. |
| `OIDC_GROUP_ROLES` | not set | At every sign-in, Rustrak would remove the user's assignments of the roles it names, on every project, including those the configuration gives. |

Rustrak also refuses an identity unless the provider says its email is verified (`email_verified`, required while `OIDC_REQUIRE_EMAIL_VERIFIED` keeps its default of `true`). It links each account to the provider's `sub` claim: once people have signed in, never change what the provider sends as `sub`, or everyone gets a new, empty account.

Decide in the identity provider who may sign in to Rustrak at all, for example by giving the application only to the groups below. A new account holds no role and sees no project, but it exists.

## Roles from the configuration

One map says who is in which group, another what each group gets in Rustrak. `rustrak_team_members` lists the accounts that exist, so people who have not signed in yet are skipped instead of failing the plan.

```terraform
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
```

Each person gets one `rustrak_project_member` per project, holding every role their groups give there: the resource owns all of a person's roles on its project.

## When changes take effect

- **Someone new:** Rustrak creates the account at their first sign-in, and the next apply gives them their roles. Until then they see nothing, so plan and apply after people sign in for the first time, for example on a schedule.
- **Someone leaves a group:** the next apply takes the roles away. Rustrak works out what a session or an API token may do on every request, from the roles its user holds at that moment, so open sessions and the person's API tokens lose that access at once.
- **Someone leaves:** remove them from the map, and delete the account in the dashboard: that also revokes the API tokens they created. The provider does not delete accounts.

The provider's token cannot change its own user's roles. Use the bootstrap token, or a token of an account that is not in the map.
