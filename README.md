Terraform Provider for PostgreSQL
=================================

[![Go version](https://img.shields.io/github/go-mod/go-version/Tozapid/terraform-provider-postgresql)](https://github.com/Tozapid/terraform-provider-postgresql/blob/main/go.mod)
[![CI](https://github.com/Tozapid/terraform-provider-postgresql/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Tozapid/terraform-provider-postgresql/actions/workflows/ci.yml?query=branch%3Amain)
[![Terraform Registry downloads](https://img.shields.io/terraform/provider/dt/2667422?label=terraform%20registry)](https://registry.terraform.io/providers/tozapid/postgresql/latest)
[![GitHub release downloads](https://img.shields.io/github/downloads/Tozapid/terraform-provider-postgresql/total?label=github%20releases)](https://github.com/Tozapid/terraform-provider-postgresql/releases)

> **This is a fork** of [cyrilgdn/terraform-provider-postgresql](https://github.com/cyrilgdn/terraform-provider-postgresql)
> The original repository is updated quite rarely, so I’m taking on the task of updating the provider to the best of my ability.

This provider allows to manage with Terraform [Postgresql](https://www.postgresql.org/) objects like databases, extensions, roles, etc.

It's published as `tozapid/postgresql` on the [Terraform registry](https://registry.terraform.io/providers/tozapid/postgresql/latest) and the [OpenTofu registry](https://search.opentofu.org/provider/tozapid/postgresql/latest), from the same signed releases.

- Documentation: <https://registry.terraform.io/providers/tozapid/postgresql/latest/docs>
- Releases: <https://github.com/Tozapid/terraform-provider-postgresql/releases>
- Issues: <https://github.com/Tozapid/terraform-provider-postgresql/issues>

Requirements
------------

- [Terraform](https://www.terraform.io/downloads.html) 0.12.x
- [Go](https://golang.org/doc/install) 1.16 (to build the provider plugin)

Building The Provider
---------------------

Clone repository to: `$GOPATH/src/github.com/Tozapid/terraform-provider-postgresql`

```sh
$ mkdir -p $GOPATH/src/github.com/Tozapid; cd $GOPATH/src/github.com/Tozapid
$ git clone git@github.com:Tozapid/terraform-provider-postgresql
```

Enter the provider directory and build the provider

```sh
$ cd $GOPATH/src/github.com/Tozapid/terraform-provider-postgresql
$ make build
```

Using the provider
----------------------

```hcl
terraform {
  required_providers {
    postgresql = {
      source  = "tozapid/postgresql"
      version = "~> 1.28"
    }
  }
}
```

Usage examples can be found in the [provider documentation](https://registry.terraform.io/providers/tozapid/postgresql/latest/docs).

To switch an existing configuration from `cyrilgdn/postgresql`, change `source` as above, then:

```sh
$ terraform init -upgrade
$ terraform state replace-provider registry.terraform.io/cyrilgdn/postgresql registry.terraform.io/tozapid/postgresql
```

OpenTofu takes the same `required_providers` block: `tozapid/postgresql` resolves to `registry.opentofu.org/tozapid/postgresql`. To switch from `cyrilgdn/postgresql` there:

```sh
$ tofu init -upgrade
$ tofu state replace-provider registry.opentofu.org/cyrilgdn/postgresql registry.opentofu.org/tozapid/postgresql
```

Developing the Provider
---------------------------

If you wish to work on the provider, you'll first need [Go](http://www.golang.org) installed on your machine (version 1.11+ is *required*). You'll also need to correctly setup a [GOPATH](http://golang.org/doc/code.html#GOPATH), as well as adding `$GOPATH/bin` to your `$PATH`.

To compile the provider, run `make build`. This will build the provider and put the provider binary in the `$GOPATH/bin` directory.

```sh
$ make build
...
$ $GOPATH/bin/terraform-provider-postgresql
...
```

In order to test the provider, you can simply run `make test`.

```sh
$ make test
```

In order to run the full suite of Acceptance tests, run `make testacc`.

*Note:*

- Acceptance tests create real resources, and often cost money to run.

```sh
$ make testacc
```

In order to manually run some Acceptance test locally, run the following commands:

```sh
# spins up a local docker postgres container
make testacc_setup 

# Load the needed environment variables for the tests
source tests/switch_superuser.sh

# Run the test(s) that you're working on as often as you want
TF_LOG=INFO go test -v ./postgresql -run ^TestAccPostgresqlRole_Basic$

# cleans the env and tears down the postgres container
make testacc_cleanup 
```

Releases
--------

A release is the first entry of [CHANGELOG.md](CHANGELOG.md). A pull request that changes the provider adds an entry on top, `## vX.Y.Z` with the next version, in sections such as `FEATURES:`, `BUG FIXES:`, `SECURITY:` or `NOTES:`, one item per change naming the resources and arguments it is about. Several pull requests may add to the same entry before it is merged. A change with nothing to tell users (CI, tests, wording) leaves the file as it is.

CI checks the first entry on every pull request. After a merge to `main` it tags a new version, builds and signs it with GoReleaser and publishes it with the entry as its release notes; the latest version itself releases nothing.
