#!/bin/sh
# Checks that an image declares its user by number, and not as root. A
# cluster that requires a non-root user can only verify a number: a name is
# resolved inside the image, where nothing checks it, and the container is
# refused. Called by the smoke tests of the API, web and site images.
# usage: scripts/image-user.sh <image>
set -eu
image="${1:?usage: scripts/image-user.sh <image>}"

user="$(docker image inspect -f '{{.Config.User}}' "$image")"
if ! printf '%s\n' "$user" | grep -Eq '^[1-9][0-9]*(:[0-9]+)?$'; then
  echo "image-user: the image user must be a non-root number, like 65532:65532 (user '$user')" >&2
  exit 1
fi
