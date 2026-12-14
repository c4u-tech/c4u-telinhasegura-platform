package errclass_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/errclass"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestOfNamesEachFailureKindWithAFixedClass(t *testing.T) {
	timeout := &net.DNSError{IsTimeout: true}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"canceled", fmt.Errorf("wrap: %w", context.Canceled), "canceled"},
		{"deadline", fmt.Errorf("wrap: %w", context.DeadlineExceeded), "timeout"},
		{"net timeout", timeout, "timeout"},
		{"network", &net.OpError{Op: "dial", Err: errors.New("refused")}, "network"},
		{"tls", &tls.CertificateVerificationError{}, "tls"},
		{"database", fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505", Message: "boom"}), "pg 23505"},
		{"url", &url.Error{Op: "Get", URL: "https://h/p?q=1", Err: errors.New("eof")}, "url Get"},
		{"url timeout", &url.Error{Op: "Get", URL: "https://h/p?q=1", Err: context.DeadlineExceeded}, "timeout"},
		{"anything else", errors.New("who knows"), "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := errclass.Of(tc.err); got != tc.want {
				t.Fatalf("class %q, want %q", got, tc.want)
			}
		})
	}
}

func TestADatabaseErrorClassNeverCarriesItsText(t *testing.T) {
	err := &pgconn.PgError{
		Code:    "22P02",
		Message: `invalid input syntax for type uuid: "kid@example.test"`,
		Detail:  "Key (email)=(kid@example.test) already exists.",
	}
	got := errclass.Of(fmt.Errorf("query %s: %w", "SELECT 1 WHERE email = 'kid@example.test'", err))
	if strings.Contains(got, "example.test") || strings.Contains(got, "SELECT") {
		t.Fatalf("class %q leaks the error text", got)
	}
}

func TestAURLErrorClassNeverCarriesTheURLOrItsQuery(t *testing.T) {
	err := &url.Error{Op: "Post", URL: "https://api.test/v1?key=SECRET&email=a@b.test", Err: errors.New("EOF")}
	got := errclass.Of(err)
	for _, bad := range []string{"SECRET", "a@b.test", "api.test", "?"} {
		if strings.Contains(got, bad) {
			t.Fatalf("class %q leaks %q", got, bad)
		}
	}
}
