#!/bin/sh
# go test through gotestsum: one line per test, colored. In GitHub Actions the
# output of a failed or skipped test is folded in a group and colors are forced
# (the log is not a terminal). A summary of the failures ends the run; the
# skipped tests are not repeated there.
set -e

format=testname
color=
if [ "$GITHUB_ACTIONS" = true ]; then
  format=github-actions
  color=--no-color=false
fi

# shellcheck disable=SC2086 # $color is empty or one flag
exec go run gotest.tools/gotestsum@v1.12.3 --format "$format" $color --hide-summary=skipped -- "$@"
