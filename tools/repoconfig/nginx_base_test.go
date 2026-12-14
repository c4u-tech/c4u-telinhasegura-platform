package repoconfig

import (
	"regexp"
	"strings"
	"testing"
)

// The web and site images are built on the official nginx image, which gets
// a security release when nginx does, and are made unprivileged here: a
// numbered user, and no path nginx writes outside /tmp. The same lines in
// both Dockerfiles, so one cannot drift from the other.
func TestTheNginxImagesAreUnprivilegedOnTheOfficialBase(t *testing.T) {
	from := regexp.MustCompile(`(?m)^FROM nginx:[0-9.]+-alpine@sha256:[0-9a-f]{64}$`)
	var setup []string
	for _, rel := range []string{"app/Dockerfile", "site/Dockerfile"} {
		body := read(t, rel)
		if !from.MatchString(body) {
			t.Errorf("%s: no FROM nginx:<version>-alpine pinned by digest", rel)
		}
		if strings.Contains(body, "nginx-unprivileged") {
			t.Errorf("%s still names the unprivileged variant", rel)
		}
		last := body[strings.LastIndex(body, "\nFROM "):]
		if !regexp.MustCompile(`(?m)^USER 101$`).MatchString(last) {
			t.Errorf("%s: the served stage does not end up as USER 101", rel)
		}
		for _, want := range []string{
			// The base is rebuilt less often than its packages are fixed.
			`apk upgrade --no-cache`,
			`/^user  nginx;/d`,
			`pid /tmp/nginx.pid;`,
			`client_body_temp_path /tmp/client_temp;`,
			`proxy_temp_path /tmp/proxy_temp;`,
			`fastcgi_temp_path /tmp/fastcgi_temp;`,
			`uwsgi_temp_path /tmp/uwsgi_temp;`,
			`scgi_temp_path /tmp/scgi_temp;`,
		} {
			if !strings.Contains(last, want) {
				t.Errorf("%s: the served stage lacks %q", rel, want)
			}
		}
		// From the comment that opens the block to the USER line.
		start := strings.Index(last, "# Unprivileged:")
		end := strings.Index(last, "\nUSER 101\n")
		if start < 0 || end < start {
			t.Errorf("%s: no block from \"# Unprivileged:\" to USER 101", rel)
			continue
		}
		setup = append(setup, last[start:end])
	}
	if len(setup) == 2 && setup[0] != setup[1] {
		t.Errorf("the unprivileged setup differs between app/Dockerfile and site/Dockerfile:\n%s\n---\n%s", setup[0], setup[1])
	}
}

// The web and site images take the static profile of the observability
// standard: the entrypoint says nothing on stdout, nginx's own text goes to
// stderr, the image's access log is removed so the JSON one is the only one,
// and SIGQUIT is the stop signal (nginx's graceful shutdown).
func TestTheNginxImagesTakeTheStaticProfile(t *testing.T) {
	var setup []string
	for _, rel := range []string{"app/Dockerfile", "site/Dockerfile"} {
		body := read(t, rel)
		last := body[strings.LastIndex(body, "\nFROM "):]
		user := strings.Index(last, "\nUSER 101\n")
		if user < 0 {
			t.Errorf("%s: no USER 101 in the served stage", rel)
			continue
		}
		for _, want := range []string{
			"\nENV NGINX_ENTRYPOINT_QUIET_LOGS=1\n",
			"\nSTOPSIGNAL SIGQUIT\n",
			"\nEXPOSE 8080\n",
		} {
			if i := strings.Index(last, want); i < user {
				t.Errorf("%s: %q is missing or comes before USER 101", rel, strings.TrimSpace(want))
			}
		}
		for _, want := range []string{
			`/^    access_log  \/var\/log\/nginx\/access.log  main;$/d`,
			`s,^error_log .*;,error_log /dev/stderr notice;,`,
			`! grep -q 'access_log' /etc/nginx/nginx.conf`,
			`grep -q '^error_log /dev/stderr notice;$' /etc/nginx/nginx.conf`,
		} {
			if !strings.Contains(last[:user], want) {
				t.Errorf("%s: the unprivileged block lacks %q", rel, want)
			}
		}
		if start := strings.Index(last, "# Unprivileged:"); start >= 0 && start < user {
			setup = append(setup, last[start:user])
		}
	}
	if len(setup) == 2 && setup[0] != setup[1] {
		t.Error("the unprivileged setup differs between app/Dockerfile and site/Dockerfile")
	}
}

// The configuration of each image writes one JSON line per request, at the
// http level (so a server added later inherits it), with the trace ids when
// the traceparent is valid, and answers the two probes without a line and
// without add_header, which would drop the server's security headers there.
func TestTheNginxConfigsLogJSONAndAnswerTheProbes(t *testing.T) {
	for _, rel := range []string{"app/deploy/default.conf", "site/nginx.conf"} {
		body := read(t, rel)
		server := strings.Index(body, "\nserver {")
		if server < 0 {
			t.Errorf("%s: no server block", rel)
			continue
		}
		top := body[:server]
		for _, want := range []string{
			"log_format with_trace escape=json",
			"log_format without_trace escape=json",
			`"trace_id":"$trace_id","span_id":"$span_id"`,
			"access_log /dev/stdout with_trace if=$trace_valid;",
			"access_log /dev/stdout without_trace if=$trace_none;",
			"map $http_traceparent $trace_valid",
			"map $request_uri $request_path",
			"map $request_time $duration_ms",
			"server_tokens off;",
		} {
			if !strings.Contains(top, want) {
				t.Errorf("%s: the http level lacks %q", rel, want)
			}
		}
		if strings.Contains(body[server:], "access_log /dev/stdout") {
			t.Errorf("%s: a server writes its own access log", rel)
		}
		for _, path := range []string{"/healthz", "/readyz"} {
			loc := regexp.MustCompile(`(?s)location = ` + path + ` \{(.*?)\n    \}`).FindStringSubmatch(body)
			if loc == nil {
				t.Errorf("%s: no location = %s", rel, path)
				continue
			}
			for _, want := range []string{"access_log off;", `return 200 "ok\n";`} {
				if !strings.Contains(loc[1], want) {
					t.Errorf("%s: location = %s lacks %q", rel, path, want)
				}
			}
			if strings.Contains(loc[1], "add_header") {
				t.Errorf("%s: location = %s sets a header, which drops the server's", rel, path)
			}
		}
	}
}
