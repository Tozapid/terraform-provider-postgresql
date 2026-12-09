# Changelog

Each release of `tozapid/postgresql` is the first entry below: CI tags it and publishes it with the entry as its release notes.

## v1.29.0

FEATURES:

- PostgreSQL 19 support: every merge to `main` is now tested against PostgreSQL 12 to 19, as superuser and as an RDS-like admin.
- `postgresql_publication`: new `all_sequences` argument, to publish every current and future sequence (`FOR ALL SEQUENCES`, PostgreSQL 19+), alone or with `all_tables`.
- `postgresql_publication`: new `except_tables` argument, the tables left out of an `all_tables` publication (`FOR ALL TABLES EXCEPT`, PostgreSQL 19+). A change is applied in place.

BUG FIXES:

- Provider: a pre-release server (`19beta1`, `19rc1`, `19devel`) is no longer refused with `error parsing version`; it has the features of its release.

## v1.28.8

BUG FIXES:

- `postgresql_role`: destroying several roles at once no longer fails with `tuple concurrently updated`. `DROP OWNED` revokes the privileges of the role, so it now waits for the grants that change the same ACLs ([#13](https://github.com/Tozapid/terraform-provider-postgresql/pull/13)).

NOTES:

- Removed the unused GitHub workflows, scripts, `.go-version` and `website/postgresql.erb`; issues are opened from forms for bug reports and feature requests ([#13](https://github.com/Tozapid/terraform-provider-postgresql/pull/13)).

## v1.28.7

NOTES:

- Internal refactoring: shared helpers for comments, feature versions and closing rows; error messages name the object they are about. No change of behavior ([#12](https://github.com/Tozapid/terraform-provider-postgresql/pull/12)).

## v1.28.6

FEATURES:

- `postgresql_grant`, `postgresql_default_privileges`: can be imported. The import ID joins the attributes with `|`, since role, database and schema names may contain the `_` of the resource ID, e.g. `app_ro|app|table|public` ([#11](https://github.com/Tozapid/terraform-provider-postgresql/pull/11)).
- `postgresql_subscription`: new write-only `conninfo_wo` and `conninfo_wo_version` (Terraform 1.11+): the connection string, password included, is never stored in the plan or the state ([#11](https://github.com/Tozapid/terraform-provider-postgresql/pull/11)).
- `postgresql_user_mapping`: new write-only `password_wo` and `password_wo_version` (Terraform 1.11+), for the `password` option. Moving a password from `options` to `password_wo` takes one apply ([#11](https://github.com/Tozapid/terraform-provider-postgresql/pull/11)).
- Provider: `sslrootcert` takes the PEM data itself as well as a file path, e.g. the RDS CA bundle from a variable or a secret. The data is written to a file of the user's cache directory, named by its hash ([#11](https://github.com/Tozapid/terraform-provider-postgresql/pull/11), [cyrilgdn#253](https://github.com/cyrilgdn/terraform-provider-postgresql/issues/253)).
- Provider: with `scheme = "awspostgres"`, an explicit `sslmode` is honored: the connection goes through `lib/pq` in that mode instead of GoCloud, e.g. `require` through a tunnel or a CNAME, or `verify-full` with the CA bundle in `sslrootcert` ([#11](https://github.com/Tozapid/terraform-provider-postgresql/pull/11), [cyrilgdn#343](https://github.com/cyrilgdn/terraform-provider-postgresql/issues/343)).

BUG FIXES:

- `postgresql_database`: destroying a database in use terminates only the connections the user may terminate. Before, a single background process or superuser connection made the whole `pg_terminate_backend` fail ([#11](https://github.com/Tozapid/terraform-provider-postgresql/pull/11)).

## v1.28.5

BUG FIXES:

- `postgresql_role`: `valid_until` no longer shows a diff on every plan. A date or an RFC 3339 instant in the configuration is kept as written when PostgreSQL reads it as the same instant it stores (`2027-01-31T00:00:00Z` and `2027-01-31 03:00:00+03`); a value without an offset is in the session time zone ([#10](https://github.com/Tozapid/terraform-provider-postgresql/pull/10)).

## v1.28.4

BUG FIXES:

- `postgresql_grant`: privileges on objects that still have the owner's default ACL (`NULL`), e.g. tables an application creates itself after the grant, are read as granted. Before, every plan wanted to grant them again ([#9](https://github.com/Tozapid/terraform-provider-postgresql/pull/9), [cyrilgdn#627](https://github.com/cyrilgdn/terraform-provider-postgresql/issues/627)).

## v1.28.3

NOTES:

- Documentation: links to this fork, the attributes of the `postgresql_schemas`, `postgresql_sequences` and `postgresql_tables` data sources and the GCP connection fixed, outdated examples removed; Markdown linted in CI ([#8](https://github.com/Tozapid/terraform-provider-postgresql/pull/8)).

## v1.28.2

FEATURES:

- **New resource:** `postgresql_role_setting`: one configuration parameter of a role, for every database or one (`ALTER ROLE ... [IN DATABASE ...] SET`) ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- **New resource:** `postgresql_database_setting`: one configuration parameter of a database, for every role (`ALTER DATABASE ... SET`) ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- **New resource:** `postgresql_event_trigger`: a function called on DDL commands, or at login on PostgreSQL 17+ ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- **New data source:** `postgresql_role`: the attributes of one role, created by Terraform or not ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- **New data source:** `postgresql_roles`: the roles of the server with their attributes ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- **New data source:** `postgresql_databases`: the databases of the server ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- **New data source:** `postgresql_views`: the views and materialized views of a database ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- `postgresql_publication`: new `schemas` argument, to publish every current and future table of these schemas (`FOR TABLES IN SCHEMA`, PostgreSQL 15+) ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- Provider: new `role` argument: every operation is made as this role (`SET ROLE`), typically a `NOLOGIN` group role of the connecting user, which then owns the objects the provider creates ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).

BUG FIXES:

- `postgresql_grant`: a grant on a database, foreign data wrapper or foreign server is made with the privileges of its owner. Without superuser it was silently lost (PostgreSQL only warns `no privileges were granted`) and planned again ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).
- `postgresql_role`: time parameters such as `statement_timeout` set outside of the provider with a unit (`30s`) are read instead of failing the refresh ([#7](https://github.com/Tozapid/terraform-provider-postgresql/pull/7)).

## v1.28.1

SECURITY:

- `postgresql_role`: when the server stores SCRAM-SHA-256 passwords (the default since PostgreSQL 14), the provider sends the SCRAM-SHA-256 hash of `password` and `password_wo` instead of the password, so a statement logged by the server (`log_statement`, pgaudit) does not hold it ([#6](https://github.com/Tozapid/terraform-provider-postgresql/pull/6)).
- Provider: the password is masked in connection errors in every escaped form it may take, not only as written ([#6](https://github.com/Tozapid/terraform-provider-postgresql/pull/6), [cyrilgdn#428](https://github.com/cyrilgdn/terraform-provider-postgresql/issues/428)).

BUG FIXES:

- `postgresql_grant`: objects dropped outside of Terraform (tables, schemas, functions, the database, the role) are skipped when they are removed from `objects` or the grant is destroyed, instead of failing ([#6](https://github.com/Tozapid/terraform-provider-postgresql/pull/6), [cyrilgdn#362](https://github.com/cyrilgdn/terraform-provider-postgresql/issues/362)).
- `postgresql_role`: destroying a role also reassigns and drops its objects and privileges in the other databases of the cluster (from `pg_shdepend`), not only in the database of the provider ([#6](https://github.com/Tozapid/terraform-provider-postgresql/pull/6), [cyrilgdn#435](https://github.com/cyrilgdn/terraform-provider-postgresql/issues/435)).

## v1.28.0

FEATURES:

- `postgresql_grant_role`: can be imported, by `<role>_<grant_role>[_<with_admin_option>]`; role names with underscores are resolved against the existing memberships ([#5](https://github.com/Tozapid/terraform-provider-postgresql/pull/5)).

BUG FIXES:

- `postgresql_grant`, `postgresql_default_privileges`, `postgresql_grant_role`: changes of privileges and memberships in parallel no longer fail with `tuple concurrently updated`: they are serialized by an advisory lock per database ([#5](https://github.com/Tozapid/terraform-provider-postgresql/pull/5), [cyrilgdn#178](https://github.com/cyrilgdn/terraform-provider-postgresql/issues/178)).
- `postgresql_role`: without the `roles` argument, the memberships of the role are left as they are, so `postgresql_grant_role` can manage them without `lifecycle { ignore_changes = [roles] }`. An empty list still revokes them all ([#5](https://github.com/Tozapid/terraform-provider-postgresql/pull/5)).

## v1.27.3

FEATURES:

- `postgresql_database`, `postgresql_extension`, `postgresql_function`, `postgresql_publication`, `postgresql_role`, `postgresql_schema`, `postgresql_server`, `postgresql_subscription`: new `comment` argument (`COMMENT ON`). When it is not set, a comment made outside of Terraform is left; an empty string removes it ([#4](https://github.com/Tozapid/terraform-provider-postgresql/pull/4)).

## v1.27.2

FEATURES:

- `postgresql_server`, `postgresql_user_mapping`, `postgresql_security_label`, `postgresql_physical_replication_slot`: can be imported ([#3](https://github.com/Tozapid/terraform-provider-postgresql/pull/3)).

BUG FIXES:

- `postgresql_publication`: the import sets the ID from the imported name; it was empty before ([#3](https://github.com/Tozapid/terraform-provider-postgresql/pull/3)).

NOTES:

- Every merge to `main` is tested against PostgreSQL 12 to 18, as superuser and as an RDS-like admin, and released ([#3](https://github.com/Tozapid/terraform-provider-postgresql/pull/3)).

## v1.27.1

The first release of this fork.

FEATURES:

- Provider: new `max_conn_retries`, `connection_retry_timeout_seconds` and `conn_max_lifetime_seconds` arguments, to retry a failing connection and to limit the lifetime of pooled connections ([cyrilgdn#576](https://github.com/cyrilgdn/terraform-provider-postgresql/pull/576)).

BUG FIXES:

- `postgresql_replication_slot`: no longer runs in a transaction, so it can be used on a replica ([cyrilgdn#648](https://github.com/cyrilgdn/terraform-provider-postgresql/pull/648)).
- `postgresql_grant`: errors while reading the privileges of columns are reported instead of being ignored.

## v1.27.0 and earlier

Releases of the original provider: see [cyrilgdn/terraform-provider-postgresql](https://github.com/cyrilgdn/terraform-provider-postgresql/releases).
