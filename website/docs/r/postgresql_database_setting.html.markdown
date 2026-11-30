---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_database_setting"
sidebar_current: "docs-postgresql-resource-postgresql_database_setting"
description: |-
  Sets a configuration parameter on a database, for every role.
---

# postgresql\_database\_setting

The ``postgresql_database_setting`` resource sets one configuration parameter on a database
([`ALTER DATABASE ... SET`](https://www.postgresql.org/docs/current/sql-alterdatabase.html)), applied to every
session in it. Parameters set on a role (`postgresql_role_setting`) take precedence.

## Usage

```hcl
resource "postgresql_database_setting" "timezone" {
  database = postgresql_database.app.name
  name     = "timezone"
  value    = "Europe/Berlin"
}
```

## Argument Reference

* `database` - (Required) The database the parameter is set for.
* `name` - (Required) The name of the parameter. Built-in names are compared case-insensitively.
* `value` - (Required) The value, as given to `SET`. List parameters take a comma-separated list, see
  `postgresql_role_setting`.

## Import

`<database>|<name>`:

```shell
$ terraform import postgresql_database_setting.timezone 'app|timezone'
```
