#!/bin/sh
# Prints the app release tag a push brought: the highest app-vX.Y.Z tag on a
# commit that <after> contains and <before> does not. Prints nothing when the
# push brought no app release. Exits 2 when an argument is not a full commit
# this checkout has. Run in a checkout with the whole history and its tags.
# Usage: store-tag.sh <before> <after>
set -eu

refuse() {
  echo "store-tag: $1" >&2
  exit 2
}

[ $# -eq 2 ] || refuse "usage: store-tag.sh <before> <after>"
for commit in "$1" "$2"; do
  printf '%s' "$commit" | grep -Eq '^[0-9a-f]{40}$' || refuse "not a full commit: $commit"
  # A branch that did not exist before the push has no previous commit.
  [ "$commit" != 0000000000000000000000000000000000000000 ] || refuse "no previous commit"
  git cat-file -e "$commit^{commit}" 2>/dev/null || refuse "unknown commit: $commit"
done

git tag --list 'app-v*' --sort=-v:refname --merged "$2" --no-merged "$1" |
  grep -E '^app-v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1
