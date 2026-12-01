---
layout: "postgresql"
page_title: "PostgreSQL: postgresql_user_mapping"
sidebar_current: "docs-postgresql-resource-postgresql_user_mapping"
description: |-
  Creates and manages a user mapping on a PostgreSQL server.
---

# postgresql\_user\_mapping

The ``postgresql_user_mapping`` resource creates and manages a user mapping on a PostgreSQL server.

## Usage

```hcl
resource "postgresql_extension" "ext_postgres_fdw" {
  name = "postgres_fdw"
}

resource "postgresql_server" "myserver_postgres" {
  server_name = "myserver_postgres"
  fdw_name    = "postgres_fdw"
  options = {
    host   = "foo"
    dbname = "foodb"
    port   = "5432"
  }

  depends_on = [postgresql_extension.ext_postgres_fdw]
}

resource "postgresql_role" "remote" {
  name = "remote"
}

resource "postgresql_user_mapping" "remote" {
  server_name = postgresql_server.myserver_postgres.server_name
  user_name   = postgresql_role.remote.name
  options = {
    user = "admin"
    password = "pass"
  }
}
```

## Argument Reference

* `user_name` - (Required) The name of an existing user that is mapped to foreign server. CURRENT_ROLE, CURRENT_USER, and USER match the name of the current user. When PUBLIC is specified, a so-called public mapping is created that is used when no user-specific mapping is applicable.
Changing this value
  will force the creation of a new resource as this value can only be set
  when the user mapping is created.
* `server_name` - (Required) The name of an existing server for which the user mapping is to be created.
Changing this value
  will force the creation of a new resource as this value can only be set
  when the user mapping is created.
* `options` - (Optional, sensitive) This clause specifies the options of the user mapping. The options typically define the actual user name and password of the mapping. Option names must be unique. The allowed option names and values are specific to the server's foreign-data wrapper.
  They are stored in the state: put the password in `password_wo` instead.
* `password_wo` - (Optional, write-only, Terraform 1.11+) The `password` option of the user mapping, never stored in the
  plan or the state. `options` must not have a `password` then. Requires `password_wo_version`.
* `password_wo_version` - (Optional) Version of `password_wo`: the password is set again only when it changes, e.g.
  to rotate it. Requires `password_wo`.

```hcl
resource "postgresql_user_mapping" "remote" {
  server_name         = postgresql_server.myserver_postgres.server_name
  user_name           = postgresql_role.remote.name
  options             = { user = "admin" }
  password_wo         = ephemeral.aws_secretsmanager_secret_version.remote.secret_string
  password_wo_version = "1"
}
```

Moving a password from `options` to `password_wo` replaces it in one apply; it then leaves the state.

## Import

A user mapping can be imported using the user name and the server name separated by a dot, e.g.

`terraform import postgresql_user_mapping.remote remote.myserver`

The ID is split at its last dot, so the user name may contain dots but the server name may not.

The imported `options` include the password. With `password_wo` in the configuration, the first apply after the
import sets it again and removes it from the state.
