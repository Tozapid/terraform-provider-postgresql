---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_event_trigger"
sidebar_current: "docs-postgresql-resource-postgresql_event_trigger"
description: |-
  Creates and manages an event trigger.
---

# postgresql\_event\_trigger

The ``postgresql_event_trigger`` resource creates and manages an
[event trigger](https://www.postgresql.org/docs/current/event-triggers.html): a function called on DDL commands
(or at login, PostgreSQL 17+) in a database. Creating one needs a superuser.

## Usage

```hcl
resource "postgresql_function" "deny_drop" {
  name     = "deny_drop"
  database = "app"
  returns  = "event_trigger"
  language = "plpgsql"
  body     = <<-EOF
    BEGIN
      RAISE EXCEPTION 'command % is disabled', tg_tag;
    END;
  EOF
}

resource "postgresql_event_trigger" "deny_drop" {
  name     = "deny_drop"
  database = "app"
  on       = "ddl_command_start"
  function = postgresql_function.deny_drop.name
  comment  = "No DROP TABLE in production"

  filter {
    variable = "TAG"
    values   = ["DROP TABLE"]
  }
}
```

## Argument Reference

* `name` - (Required) The name of the event trigger.
* `on` - (Required) The event: `ddl_command_start`, `ddl_command_end`, `sql_drop`, `table_rewrite` or `login`
  (PostgreSQL 17+).
* `function` - (Required) The function called, taking no argument and returning `event_trigger`.
* `function_schema` - (Optional) The schema of the function. Default `public`.
* `database` - (Optional) The database of the event trigger. The database of the provider when not set.
* `filter` - (Optional) Fires the trigger only for some commands:
  * `variable` - (Required) `TAG`, the only filter variable of PostgreSQL.
  * `values` - (Required) The command tags, e.g. `DROP TABLE`, compared case-insensitively.
* `status` - (Optional) `enable` (default), `disable`, `enable_replica` or `enable_always`.
* `owner` - (Optional) The owner, which must be a superuser. The current user when not set.
* `comment` - (Optional) The comment of the event trigger (`COMMENT ON`). When it is not set, the comment is left
  as it is; an empty string removes it.

Changing `name`, `database`, `on`, `function`, `function_schema` or `filter` makes a new event trigger.

## Import

`<database>.<name>`:

```shell
$ terraform import postgresql_event_trigger.deny_drop app.deny_drop
```
