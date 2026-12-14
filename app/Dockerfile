# The web app image: the release web build, made in the first stage, served
# by nginx, made unprivileged below, on 8080 with /config.json and the
# security headers rendered at start. `docker build` on this directory is the whole build:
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

# nginx:1.30.8-alpine
FROM nginx:1.30.8-alpine@sha256:8eb04fe3b385090e9aa02961f77398ad09b6bf33ab07f6669a5bb7acce22c0d3
# Unprivileged: the official image starts as root and writes its pid and its
# temporary files under paths only root can write. These lines drop the
# switch to the nginx user and move every path nginx writes to /tmp, so the
# image runs as user 101 (nginx). It also sends nginx's own text to stderr and
# drops the image's access log, so the one in default.conf is the only one. The
# greps fail the build if an edit did not take; the smoke test, which starts
# the image, is what proves it serves.
# The packages are upgraded first: the base is rebuilt less often than its
# packages get security fixes, and a pinned digest never picks them up.
RUN apk upgrade --no-cache \
 && sed -i '/^user  nginx;/d' /etc/nginx/nginx.conf \
 && sed -i 's,^pid .*;,pid /tmp/nginx.pid;,' /etc/nginx/nginx.conf \
 && sed -i 's,^error_log .*;,error_log /dev/stderr notice;,' /etc/nginx/nginx.conf \
 && sed -i '/^    access_log  \/var\/log\/nginx\/access.log  main;$/d' /etc/nginx/nginx.conf \
 && sed -i '/^http {/a\    client_body_temp_path /tmp/client_temp;\n    proxy_temp_path /tmp/proxy_temp;\n    fastcgi_temp_path /tmp/fastcgi_temp;\n    uwsgi_temp_path /tmp/uwsgi_temp;\n    scgi_temp_path /tmp/scgi_temp;' /etc/nginx/nginx.conf \
 && ! grep -q 'access_log' /etc/nginx/nginx.conf \
 && ! grep -q '^user' /etc/nginx/nginx.conf \
 && grep -q '^pid /tmp/nginx.pid;$' /etc/nginx/nginx.conf \
 && grep -q '^error_log /dev/stderr notice;$' /etc/nginx/nginx.conf \
 && [ "$(grep -c '_temp_path /tmp/' /etc/nginx/nginx.conf)" = 5 ]
USER 101
# The entrypoint writes nothing to stdout: only the access log goes there.
ENV NGINX_ENTRYPOINT_QUIET_LOGS=1
# SIGQUIT is nginx's graceful shutdown.
STOPSIGNAL SIGQUIT
EXPOSE 8080
COPY deploy/default.conf /etc/nginx/conf.d/default.conf
COPY --chmod=755 deploy/render-config.sh /usr/local/bin/render-config.sh
COPY --chmod=755 deploy/40-telinha-config.sh /docker-entrypoint.d/40-telinha-config.sh
COPY --from=build /src/build/web /usr/share/nginx/html
