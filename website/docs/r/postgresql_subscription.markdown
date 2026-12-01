---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_subscription"
sidebar_current: "docs-postgresql-resource-postgresql_subscription"
description: |-
Creates and manages a subscription in a PostgreSQL server database.
---

# postgresql_subscription

The `postgresql_subscription` resource creates and manages a publication on a PostgreSQL
server.

## Usage

```hcl
resource "postgresql_subscription" "subscription" {
  name          = "subscription"
  conninfo      = "host=localhost port=5432 dbname=mydb user=postgres password=postgres"
  publications  = ["publication"]
}
```

## Argument Reference

- `name` - (Required) The name of the publication.
- `conninfo` - (Optional, sensitive) The connection string to the publisher. It should follow the [keyword/value format](https://www.postgresql.org/docs/current/libpq-connect.html#LIBPQ-CONNSTRING).
  It is stored in the state, password included: see `conninfo_wo`. One of `conninfo` and `conninfo_wo` is required;
  a change recreates the subscription.
- `conninfo_wo` - (Optional, write-only, Terraform 1.11+) The connection string, never stored in the plan or the
  state. Requires `conninfo_wo_version`.
- `conninfo_wo_version` - (Optional) Version of `conninfo_wo`: a change recreates the subscription with the new
  connection string, as a change of `conninfo` does. Requires `conninfo_wo`.
- `publications` - (Required) Names of the publications on the publisher to subscribe to
- `database` - (Optional) Which database to create the subscription on. Defaults to provider database.
- `create_slot` - (Optional) Specifies whether the command should create the replication slot on the publisher. Default behavior is true
- `slot_name` - (Optional) Name of the replication slot to use. The default behavior is to use the name of the subscription for the slot name
- `comment` - (Optional) The comment of the subscription (`COMMENT ON`). When it is not set, the comment is left
  as it is, including one set outside of Terraform; an empty string removes it.

A subscription imported and then managed with `conninfo_wo` is recreated by the first apply: the imported state has
`conninfo` and no `conninfo_wo_version`.

## Postgres documentation

- <https://www.postgresql.org/docs/current/sql-createsubscription.html>
