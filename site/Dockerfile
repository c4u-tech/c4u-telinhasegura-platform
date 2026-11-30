# The site image: static pages on
# unprivileged nginx, 8080. The base is pinned by digest; bump it together
# with the tag in its comment.

# nginxinc/nginx-unprivileged:stable-alpine (nginx 1.30.5)
FROM nginxinc/nginx-unprivileged:stable-alpine@sha256:f5116ed4606f3eb015dd4a8e28cb9b351476dc0ad4bc6e9f93b19cec130cdf03
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY public/ /usr/share/nginx/html/
