#!/usr/bin/env bash
#
# Computes the next release version from the commits made since the latest
# stable tag (vX.Y.Z), following Conventional Commits:
#
#   - "type!: ..." or a "BREAKING CHANGE:" footer -> major
#   - "feat: ..." / "feat(scope): ..."            -> minor
#   - anything else                               -> patch
#
# Prints key=value lines (previous, version, bump). When GITHUB_OUTPUT is set
# the same lines are appended to it. "version" is empty when there is nothing
# to release.
set -euo pipefail

previous=$(git tag --merged HEAD --list 'v*' \
  | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' \
  | sort -V \
  | tail -n 1 || true)

if [ -n "$previous" ]; then
  range="${previous}..HEAD"
  base="${previous#v}"
else
  range="HEAD"
  base="0.0.0"
fi

subjects=$(git log --format='%s' "$range")
bodies=$(git log --format='%b' "$range")

bump=""
if [ -n "$subjects" ]; then
  if grep -qE '^[a-zA-Z]+(\([^)]*\))?!:' <<<"$subjects" \
    || grep -qE '^BREAKING[ -]CHANGE:' <<<"$bodies"; then
    bump="major"
  elif grep -qE '^feat(\([^)]*\))?:' <<<"$subjects"; then
    bump="minor"
  else
    bump="patch"
  fi
fi

IFS=. read -r major minor patch <<<"$base"
case "$bump" in
  major) version="v$((major + 1)).0.0" ;;
  minor) version="v${major}.$((minor + 1)).0" ;;
  patch) version="v${major}.${minor}.$((patch + 1))" ;;
  *) version="" ;;
esac

out="previous=${previous}
version=${version}
bump=${bump}"

echo "$out"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "$out" >>"$GITHUB_OUTPUT"
fi
