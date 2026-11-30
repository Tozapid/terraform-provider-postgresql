---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_role"
sidebar_current: "docs-postgresql-data-source-postgresql_role"
description: |-
  Reads the attributes of a role.
---

# postgresql\_role

The ``postgresql_role`` data source reads a role, created by Terraform or not.

## Usage

```hcl
data "postgresql_role" "app" {
  name = "app"
}
```

## Argument Reference

* `name` - (Required) The name of the role. The read fails if it does not exist.

## Attributes Reference

* `login`, `superuser`, `inherit`, `create_role`, `create_database`, `replication`, `bypass_row_level_security` -
  The attributes of the role.
* `connection_limit` - The connection limit, -1 for none.
* `valid_until` - Until when the password is valid, `infinity` when always.
* `roles` - The roles it is a member of, sorted.
* `comment` - The comment of the role, empty when none.
* `settings` - The configuration parameters set on the role for every database (`ALTER ROLE ... SET`), by name.
