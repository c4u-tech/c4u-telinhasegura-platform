// Package errclass names an error for a log line without its text. Error
// text can carry what a log must not: a pgx error quotes the SQL and the
// values bound to it, a URL error carries the whole URL with its query, an
// SMTP reply echoes the recipient. The class is a short fixed string drawn
// from a small set, so it is safe to log and cheap to aggregate.
package errclass

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/url"

	"github.com/jackc/pgx/v5/pgconn"
)

// Of returns the class of err: "" for nil, otherwise one of "canceled",
// "timeout", "tls", "network", "pg <SQLSTATE>", "url <operation>" or
// "other". It never includes err's message, the URL or any value.
func Of(err error) string {
	var pgErr *pgconn.PgError
	var cert *tls.CertificateVerificationError
	var urlErr *url.Error
	var netErr net.Error
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &pgErr):
		return "pg " + pgErr.Code
	case errors.As(err, &cert):
		return "tls"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &urlErr):
		// Op is the request method, never the URL.
		return "url " + urlErr.Op
	case errors.As(err, &netErr):
		return "network"
	default:
		return "other"
	}
}
