#!/bin/sh
# Builds one component's image as CI's images job does before the smoke
# test: telinhasegura-<component>:smoke, with the revision label. `docker
# build` on the context is the whole build. Nothing is pushed.
# usage: scripts/publish-image.sh build <component> <revision>
#   component: api | web | site; revision: a 40-hex commit SHA
# Only VERSION is a build argument: build arguments land in the image's
# provenance.
set -eu
usage() {
  echo "usage: scripts/publish-image.sh build <component> <revision>" >&2
  exit 1
}
[ "$#" -eq 3 ] && [ "$1" = build ] || usage
component="$2"
revision="$3"
printf '%s' "$revision" | grep -Eq '^[0-9a-f]{40}$' || usage
case "$component" in
  api) ctx=backend ;;
  web) ctx=app ;;
  site) ctx=site ;;
  *) usage ;;
esac
cd "$(dirname "$0")/.."

docker build --build-arg "VERSION=$revision" \
  --label "org.opencontainers.image.revision=$revision" \
  --label "org.opencontainers.image.source=https://github.com/c4u-tech/c4u-telinhasegura-platform" \
  -t "telinhasegura-$component:smoke" "$ctx"
