#!/usr/bin/env bash
#
# Reads the release to make from the first entry of CHANGELOG.md, which must
# start with "## vX.Y.Z", and checks it against the released tags:
#
#   - a version below the latest release, or released already, fails;
#   - the latest release itself (a change without its own entry, such as CI or
#     documentation) means there is nothing to release;
#   - a newer version is released, with the text of the entry as its notes.
#
# Prints key=value lines (previous, version). "version" is empty when there is
# nothing to release. When GITHUB_OUTPUT is set the same lines are appended to
# it. With a file argument, the notes of the entry are written to that file.
set -euo pipefail

changelog=${CHANGELOG:-CHANGELOG.md}
notes_file=${1:-}

heading=$(grep -m 1 -E '^## ' "$changelog" || true)
if ! [[ "$heading" =~ ^##\ (v[0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
  echo "::error file=${changelog}::the first entry must start with '## vX.Y.Z', found '${heading}'" >&2
  exit 1
fi
current=${BASH_REMATCH[1]}

previous=$(git tag --list 'v*' \
  | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' \
  | sort -V \
  | tail -n 1 || true)

version=""
if [ "$current" = "$previous" ]; then
  version=""
elif git rev-parse -q --verify "refs/tags/${current}" >/dev/null \
  || { [ -n "$previous" ] && [ "$(printf '%s\n%s\n' "$previous" "$current" | sort -V | tail -n 1)" != "$current" ]; }; then
  echo "::error file=${changelog}::${current} is below the latest release ${previous}" >&2
  exit 1
else
  version=$current
fi

if [ -n "$notes_file" ]; then
  # The lines between the first heading and the next one, without the blank
  # lines around them.
  awk '/^## /{n++; next} n==1' "$changelog" \
    | sed -e '/./,$!d' \
    | sed -e ':a' -e '/^\n*$/{$d;N;ba' -e '}' >"$notes_file"
  if ! [ -s "$notes_file" ]; then
    echo "::error file=${changelog}::the entry ${current} is empty" >&2
    exit 1
  fi
fi

out="previous=${previous}
version=${version}"

echo "$out"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "$out" >>"$GITHUB_OUTPUT"
fi
