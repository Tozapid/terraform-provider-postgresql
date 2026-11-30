---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_role_setting"
sidebar_current: "docs-postgresql-resource-postgresql_role_setting"
description: |-
  Sets a configuration parameter on a role, for every database or for one database.
---

# postgresql\_role\_setting

The ``postgresql_role_setting`` resource sets one configuration parameter on a role
([`ALTER ROLE ... [IN DATABASE ...] SET`](https://www.postgresql.org/docs/current/sql-alterrole.html)),
applied when the role starts a session. One resource manages one parameter: the other parameters of the role are
left alone.

## Usage

```hcl
resource "postgresql_role_setting" "app_work_mem" {
  role  = postgresql_role.app.name
  name  = "work_mem"
  value = "64MB"
}

# Only when the role is connected to the database "reporting".
resource "postgresql_role_setting" "app_search_path" {
  role     = postgresql_role.app.name
  database = "reporting"
  name     = "search_path"
  value    = "\"$user\", reporting, public"
}

# A parameter of an extension (a superuser is needed for most of them).
resource "postgresql_role_setting" "audit" {
  role  = postgresql_role.app.name
  name  = "pgaudit.log"
  value = "write, ddl"
}
```

~> **Note:** `postgresql_role` already manages `search_path`, `statement_timeout`,
`idle_in_transaction_session_timeout` and `role` (`assume_role`) of a role for every database. Set those there,
not with this resource, or both resources fight over them. Per database (`database` set) there is no conflict.

## Argument Reference

* `role` - (Required) The role the parameter is set for.
* `database` - (Optional) Only when the role is connected to this database (`ALTER ROLE ... IN DATABASE`). Every
  database when not set.
* `name` - (Required) The name of the parameter, e.g. `statement_timeout` or `pgaudit.log`. Built-in names are
  compared case-insensitively, as PostgreSQL does (`timezone` and `TimeZone`).
* `value` - (Required) The value, as given to `SET`, e.g. `30s` or `64MB`. List parameters (`search_path`,
  `temp_tablespaces`, `session_preload_libraries`, `local_preload_libraries`) take a comma-separated list: each
  element is passed on its own, so `"a, b"` is the two schemas `a` and `b`.

Changing `role`, `database` or `name` makes a new resource; changing `value` updates it. Destroying it resets the
parameter.

## Import

`<role>|<database>|<name>`, the database empty for every database:

```shell
$ terraform import postgresql_role_setting.app_work_mem 'app||work_mem'
$ terraform import postgresql_role_setting.app_search_path 'app|reporting|search_path'
```
