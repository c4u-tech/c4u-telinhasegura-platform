package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/logging"
)

// A writer that is not the request log's recorder (a unit test, a future
// layer) must not stop the failure line from being written.
func TestTheFailureLineIsLoggedWithAPlainResponseWriter(t *testing.T) {
	var out bytes.Buffer
	s := &Server{Log: logging.New(&out)}

	s.fail(httptest.NewRecorder(), errors.New("boom"))

	if !strings.Contains(out.String(), `"msg":"request failed"`) {
		t.Fatalf("no failure line: %q", out.String())
	}
}

func TestAPanickingHandlerStillLeavesAnAccessLine(t *testing.T) {
	var out bytes.Buffer
	s := &Server{Log: logging.New(&out)}
	h := s.requestLog(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))

	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed, want it re-raised")
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/version", nil))
	}()

	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("want one access line, got %q", out.String())
	}
	if line["msg"] != "request" || line["http.response.status_code"] != float64(500) {
		t.Fatalf("got %v, want an access line with status 500", line)
	}
}
