---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_publication"
sidebar_current: "docs-postgresql-resource-postgresql_publication"
description: |-
Creates and manages a publication in a PostgreSQL server database.
---

# postgresql_publication

The `postgresql_publication` resource creates and manages a publication on a PostgreSQL
server.

## Usage

```hcl
resource "postgresql_publication" "publication" {
  name  = "publication"
  tables = ["public.test","another_schema.test"]
}
```

All the tables but some, and the sequences (PostgreSQL 19 or above):

```hcl
resource "postgresql_publication" "everything" {
  name          = "everything"
  all_tables    = true
  except_tables = ["public.audit_log"]
  all_sequences = true
}
```

## Argument Reference

- `name` - (Required) The name of the publication.
- `database` - (Optional) Which database to create the publication on. Defaults to provider database.
- `tables` - (Optional) Which tables add to the publication. By defaults no tables added. Format of table is `<schema_name>.<table_name>`. If `<schema_name>` is not specified - default database schema will be used.  Table string must be listed in alphabetical order.
- `all_tables` - (Optional) Should be ALL TABLES added to the publication. Defaults to 'false'
- `except_tables` - (Optional) Tables left out of an `all_tables` publication (`FOR ALL TABLES EXCEPT`),
  PostgreSQL 19 or above. Format of table is `<schema_name>.<table_name>`. Needs `all_tables = true`; a change is
  applied in place (`ALTER PUBLICATION ... SET ALL TABLES EXCEPT`).
- `all_sequences` - (Optional) Publishes every current and future sequence of the database (`FOR ALL SEQUENCES`),
  PostgreSQL 19 or above. Can be combined with `all_tables`, not with `tables` or `schemas`. Defaults to 'false';
  a change recreates the publication.
- `schemas` - (Optional) Publishes every current and future table of these schemas (`FOR TABLES IN SCHEMA`),
  PostgreSQL 15 or above. Can be combined with `tables`, not with `all_tables`; the tables published through their
  schema are not listed in `tables`.
- `owner` - (Optional) Who owns the publication. Defaults to provider user.
- `drop_cascade` - (Optional) Should all subsequent resources of the publication be dropped. Defaults to 'false'
- `publish_param` - (Optional) Which 'publish' options should be turned on. Default to 'insert','update','delete'
- `publish_via_partition_root_param` - (Optional) Should be option 'publish_via_partition_root' be turned on. Default to 'false'
- `comment` - (Optional) The comment of the publication (`COMMENT ON`). When it is not set, the comment is left
  as it is, including one set outside of Terraform; an empty string removes it.

## Import Example

Publication can be imported using this format:

```shell
$ terraform import postgresql_publication.publication {{database_name}}.{{publication_name}}
```
