---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_databases"
sidebar_current: "docs-postgresql-data-source-postgresql_databases"
description: |-
  Lists the databases of the server.
---

# postgresql\_databases

The ``postgresql_databases`` data source lists the databases of the server.

## Usage

```hcl
data "postgresql_databases" "apps" {
  not_like_all_patterns = ["rdsadmin"]
}
```

## Argument Reference

* `include_templates` - (Optional) Whether to include the template databases (`template0`, `template1`...).
  Default `false`.
* `like_any_patterns`, `like_all_patterns`, `not_like_all_patterns`, `regex_pattern` - (Optional) Filters on the
  database names, as for `postgresql_roles`.

## Attributes Reference

* `databases` - The databases, sorted by name, each with `name`, `owner`, `encoding`, `lc_collate`, `lc_ctype`,
  `allow_connections`, `is_template`, `connection_limit`, `tablespace_name` and `comment`.
