# The web app image: the release web build, made in the first stage, served
# by unprivileged nginx on 8080 with /config.json and the security headers
# rendered at start. `docker build` on this directory is the whole build:
# nothing runs before it. The bases are pinned by digest; bump each together
# with the tag in its comment.

# The build stage is always linux/amd64: that is the architecture of the
# Flutter SDK archive published with a checksum. Its output, the web build,
# is the same on every architecture. FLUTTER_VERSION is the version the
# workflows install too (tools/repoconfig checks they agree); bump it
# together with FLUTTER_SHA256, the checksum the Flutter release list
# publishes for the Linux archive of that version.
# debian:13-slim
FROM --platform=linux/amd64 debian:13-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS build
ARG FLUTTER_VERSION=3.47.6
ARG FLUTTER_SHA256=f1631b9c2c8b3529323db412b0d1beacf4a748f8783b0d7cf599a8fd5f461675
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git unzip xz-utils \
 && rm -rf /var/lib/apt/lists/*
RUN curl -fsSLo /tmp/flutter.tar.xz "https://storage.googleapis.com/flutter_infra_release/releases/stable/linux/flutter_linux_${FLUTTER_VERSION}-stable.tar.xz" \
 && echo "${FLUTTER_SHA256}  /tmp/flutter.tar.xz" | sha256sum -c - \
 && tar -xJf /tmp/flutter.tar.xz -C /opt \
 && rm /tmp/flutter.tar.xz \
 && git config --global --add safe.directory /opt/flutter
ENV PATH=/opt/flutter/bin:$PATH
WORKDIR /src
COPY pubspec.yaml pubspec.lock ./
RUN flutter pub get --enforce-lockfile
COPY . .
# No environment value, only RUNTIME_CONFIG, which makes the app read
# /config.json; CanvasKit served from the image, not a CDN.
RUN flutter build web --release --no-web-resources-cdn --dart-define=RUNTIME_CONFIG=true

# nginxinc/nginx-unprivileged:stable-alpine (nginx 1.30.5)
FROM nginxinc/nginx-unprivileged:stable-alpine@sha256:15c994d10d6d78658721c3bcafff14cb281fba2a4bdf9d5ba92c416a472516e3
COPY deploy/default.conf /etc/nginx/conf.d/default.conf
COPY --chmod=755 deploy/render-config.sh /usr/local/bin/render-config.sh
COPY --chmod=755 deploy/40-telinha-config.sh /docker-entrypoint.d/40-telinha-config.sh
COPY --from=build /src/build/web /usr/share/nginx/html
