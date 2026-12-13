package httpapi

import (
	"net/http"
	"os"
	"strings"
)

// resolveVersion is the version the process is running: the service.version
// in OTEL_RESOURCE_ATTRIBUTES when the environment sets a non-empty one,
// else the build value, else "dev". The value is returned as written,
// without percent-decoding. lookup is os.LookupEnv in production.
func resolveVersion(build string, lookup func(string) (string, bool)) string {
	if attrs, ok := lookup("OTEL_RESOURCE_ATTRIBUTES"); ok {
		for _, pair := range strings.Split(attrs, ",") {
			k, v, found := strings.Cut(pair, "=")
			if v = strings.TrimSpace(v); found && strings.TrimSpace(k) == "service.version" && v != "" {
				return v
			}
		}
	}
	if build != "" {
		return build
	}
	return "dev"
}

// version reports the running version, as /livez does, on a public route
// that shares the per-IP budget.
func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"version": resolveVersion(s.Version, os.LookupEnv)})
}
