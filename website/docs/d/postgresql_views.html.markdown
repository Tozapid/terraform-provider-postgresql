---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_views"
sidebar_current: "docs-postgresql-data-source-postgresql_views"
description: |-
  Lists the views of a database.
---

# postgresql\_views

The ``postgresql_views`` data source lists the views, and materialized views, of a database.

## Usage

```hcl
data "postgresql_views" "reporting" {
  database = "app"
  schemas  = ["reporting"]
}

resource "postgresql_grant" "reporting_views" {
  database    = "app"
  schema      = "reporting"
  role        = "analyst"
  object_type = "table"
  objects     = data.postgresql_views.reporting.views[*].object_name
  privileges  = ["SELECT"]
}
```

## Argument Reference

* `database` - (Required) The database to list the views of.
* `schemas` - (Optional) The schemas to list the views of. Every schema but `pg_catalog` and `information_schema`
  when not set.
* `include_materialized` - (Optional) Whether to include materialized views. Default `true`.
* `like_any_patterns`, `like_all_patterns`, `not_like_all_patterns`, `regex_pattern` - (Optional) Filters on the
  view names, as for `postgresql_roles`.

## Attributes Reference

* `views` - The views, sorted by schema and name, each with `object_name`, `schema_name`, `owner` and
  `materialized`.
