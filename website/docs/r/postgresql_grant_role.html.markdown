---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_grant_role"
sidebar_current: "docs-postgresql-resource-postgresql_grant_role"
description: |-
  Creates and manages membership in a role to one or more other roles.
---

# postgresql\_grant\_role

The ``postgresql_grant_role`` resource creates and manages membership in a role to one or more other roles in a non-authoritative way.

When using ``postgresql_grant_role`` resource it is likely because the PostgreSQL role you are modifying was created outside of this provider.

~> **Note:** This resource needs PostgreSQL version 9 or above.

## Usage

```hcl
resource "postgresql_grant_role" "grant_root" {
  role              = "root"
  grant_role        = "application"
  with_admin_option = true
}
```

~> **Note:** A `postgresql_role` without the `roles` attribute leaves the memberships of its role alone, so
`postgresql_grant_role` can manage them without `lifecycle { ignore_changes = [roles] }` (which is still harmless).
Do not set `roles` on a role whose memberships `postgresql_grant_role` manages: both would fight over them.

```hcl
resource "postgresql_role" "bob" {
  name = "bob"
}

resource "postgresql_grant_role" "bob_admin" {
  role       = postgresql_role.bob.name
  grant_role = "admin"
}
```

## Argument Reference

* `role` - (Required) The name of the role that is granted a new membership.
* `grant_role` - (Required) The name of the role that is added to `role`.
* `with_admin_option` - (Optional) Giving ability to grant membership to others or not for `role`. (Default: false)

## Import

A role membership can be imported by the ID it has in the state, `<role>_<grant_role>_<with_admin_option>`, or
by `<role>_<grant_role>`; `with_admin_option` is read from the database, e.g.

`terraform import postgresql_grant_role.bob_admin bob_admin`

Role names may contain underscores themselves: the import looks up which split of the ID is an existing membership,
and fails if several are.
