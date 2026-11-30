---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_roles"
sidebar_current: "docs-postgresql-data-source-postgresql_roles"
description: |-
  Lists the roles of the server.
---

# postgresql\_roles

The ``postgresql_roles`` data source lists the roles of the server, with their attributes.

## Usage

```hcl
data "postgresql_roles" "services" {
  like_any_patterns = ["%_service"]
  login             = true
}

output "service_roles" {
  value = data.postgresql_roles.services.roles[*].name
}
```

## Argument Reference

* `login` - (Optional) Only the roles that may (`true`) or may not (`false`) log in. Every role when not set.
* `include_system_roles` - (Optional) Whether to include the predefined `pg_*` roles. Default `false`.
* `like_any_patterns`, `like_all_patterns`, `not_like_all_patterns` - (Optional) Expressions matched against role
  names with `LIKE ANY`, `LIKE ALL` and `NOT LIKE ALL`.
* `regex_pattern` - (Optional) A regular expression matched against role names (`~`).

## Attributes Reference

* `roles` - The roles, sorted by name, each with the attributes of the `postgresql_role` data source: `name`,
  `login`, `superuser`, `inherit`, `create_role`, `create_database`, `replication`, `bypass_row_level_security`,
  `connection_limit`, `valid_until`, `roles`, `comment` and `settings`.
