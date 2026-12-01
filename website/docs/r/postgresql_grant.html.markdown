---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_grant"
sidebar_current: "docs-postgresql-resource-postgresql_grant"
description: |-
  Creates and manages privileges given to a user for a database schema.
---

# postgresql\_grant

The ``postgresql_grant`` resource creates and manages privileges given to a user for a database schema.

See [PostgreSQL documentation](https://www.postgresql.org/docs/current/sql-grant.html)

~> **Note:** This resource needs Postgresql version 9 or above.
~> **Note:** Using column & table grants on the _same_ table with the _same_ privileges can lead to unexpected behaviours.

## Usage

```hcl
# Grant SELECT privileges on 2 tables
resource "postgresql_grant" "readonly_tables" {
  database    = "test_db"
  role        = "test_role"
  schema      = "public"
  object_type = "table"
  objects     = ["table1", "table2"]
  privileges  = ["SELECT"]
}

# Grant SELECT & INSERT privileges on 2 columns in 1 table
resource "postgresql_grant" "read_insert_column" {
  database    = "test_db"
  role        = "test_role"
  schema      = "public"
  object_type = "column"
  objects     = ["table1"]
  columns     = ["col1", "col2"]
  privileges  = ["UPDATE", "INSERT"]
}
```

## Argument Reference

* `role` - (Required) The name of the role to grant privileges on, Set it to "public" for all roles.
* `database` - (Required) The database to grant privileges on for this role.
* `schema` - The database schema to grant privileges on for this role (Required except if object_type is "database")
* `object_type` - (Required) The PostgreSQL object type to grant the privileges on (one of: database, schema, table, sequence, function, procedure, routine, foreign_data_wrapper, foreign_server, column).
* `privileges` - (Required) The list of privileges to grant. There are different kinds of privileges: SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER, CREATE, CONNECT, TEMPORARY, EXECUTE, and USAGE. An empty list could be provided to revoke all privileges for this role.
* `objects` - (Optional) The objects upon which to grant the privileges. An empty list (the default) means to grant permissions on _all_ objects of the specified type. You cannot specify this option if the `object_type` is `database` or `schema`. When `object_type` is `column`, only one value is allowed.
* `columns` - (Optional) The columns upon which to grant the privileges. Required when `object_type` is `column`. You cannot specify this option if the `object_type` is not `column`.
* `with_grant_option` - (Optional) Whether the recipient of these privileges can grant the same privileges to others. Defaults to false.

Objects dropped outside of Terraform (tables, schemas, functions, the database or the role) have nothing left to
revoke: removing them from `objects`, or destroying the grant, skips them instead of failing.

## Examples

Revoke default accesses for public schema:

```hcl
resource "postgresql_grant" "revoke_public" {
  database    = "test_db"
  role        = "public"
  schema      = "public"
  object_type = "schema"
  privileges  = []
}
```

## Import

The ID of a grant joins its attributes with `_`, which role, database and schema names may contain too, so it is
not used to import. The import ID joins them with `|` instead:

```text
role|database|object_type[|schema[|objects[|columns[|privilege]]]]
```

`objects` and `columns` are comma-separated; the schema is empty for `database`, `foreign_data_wrapper` and
`foreign_server`. The privileges are read from PostgreSQL. `with_grant_option` is not: it is `false` after the import.
A column grant has one privilege: when the role has several on these columns, add the one to import.

```shell
$ terraform import postgresql_grant.connect 'app_ro|app|database'
$ terraform import postgresql_grant.tables 'app_ro|app|table|public'
$ terraform import postgresql_grant.some_tables 'app_ro|app|table|public|orders,invoices'
$ terraform import postgresql_grant.server 'app_ro|app|foreign_server||remote'
$ terraform import postgresql_grant.columns 'app_ro|app|column|public|orders|id,total|SELECT'
```

An import of a grant the role does not have fails.
