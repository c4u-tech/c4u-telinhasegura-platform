package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/curation"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/session"
	"github.com/jackc/pgx/v5/pgconn"
)

// A moderation handler reached without withRole (a route registered with
// the wrong kind) fails as a 500, and never acts and never panics.
func TestModerateWithoutWithRoleFailsInternal(t *testing.T) {
	s := &Server{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	acted := false
	h := s.moderate(func(context.Context, curation.Moderation, string) error { acted = true; return nil })

	r := httptest.NewRequest(http.MethodPost, "/v1/moderation/videos/x/remove", strings.NewReader(`{"reason":"Motivo claro."}`))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, session.Session{AccountID: "a"}))
	w := httptest.NewRecorder()
	h(w, r)

	if w.Code != http.StatusInternalServerError || acted {
		t.Fatalf("status %d, acted %v", w.Code, acted)
	}
}

// The catch-all failure path logs the class of a database error, never its
// text: pgx errors can quote the SQL and the values bound to it.
func TestARequestFailureDoesNotLogTheDatabaseMessage(t *testing.T) {
	var out bytes.Buffer
	s := &Server{Log: slog.New(slog.NewJSONHandler(&out, nil))}
	dbErr := fmt.Errorf("insert: %w", &pgconn.PgError{
		Code:    "23505",
		Message: `duplicate key value (kid@example.test) in "INSERT INTO accounts (email) VALUES ($1)"`,
	})

	w := httptest.NewRecorder()
	s.fail(w, dbErr)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", w.Code)
	}
	line := out.String()
	for _, leaked := range []string{"kid@example.test", "INSERT INTO", "duplicate key"} {
		if strings.Contains(line, leaked) {
			t.Fatalf("log line leaks %q: %s", leaked, line)
		}
	}
	if !strings.Contains(line, `"error_class":"pg 23505"`) {
		t.Fatalf("log line has no error_class: %s", line)
	}
}
