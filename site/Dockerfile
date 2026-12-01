# The site image: static pages on nginx, made unprivileged below, on 8080.
# The base is the official image, which gets a security release when nginx
# does; it is pinned by digest: bump the digest together with the tag, here
# and in app/Dockerfile.

# nginx:1.30.8-alpine
FROM nginx:1.30.8-alpine@sha256:8eb04fe3b385090e9aa02961f77398ad09b6bf33ab07f6669a5bb7acce22c0d3
# Unprivileged: the official image starts as root and writes its pid and its
# temporary files under paths only root can write. These lines drop the
# switch to the nginx user and move every path nginx writes to /tmp, so the
# image runs as user 101 (nginx). The greps fail the build if an edit did not
# take; the smoke test, which starts the image, is what proves it serves.
# The packages are upgraded first: the base is rebuilt less often than its
# packages get security fixes, and a pinned digest never picks them up.
RUN apk upgrade --no-cache \
 && sed -i '/^user  nginx;/d' /etc/nginx/nginx.conf \
 && sed -i 's,^pid .*;,pid /tmp/nginx.pid;,' /etc/nginx/nginx.conf \
 && sed -i '/^http {/a\    client_body_temp_path /tmp/client_temp;\n    proxy_temp_path /tmp/proxy_temp;\n    fastcgi_temp_path /tmp/fastcgi_temp;\n    uwsgi_temp_path /tmp/uwsgi_temp;\n    scgi_temp_path /tmp/scgi_temp;' /etc/nginx/nginx.conf \
 && ! grep -q '^user' /etc/nginx/nginx.conf \
 && grep -q '^pid /tmp/nginx.pid;$' /etc/nginx/nginx.conf \
 && [ "$(grep -c '_temp_path /tmp/' /etc/nginx/nginx.conf)" = 5 ]
USER 101
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY public/ /usr/share/nginx/html/
