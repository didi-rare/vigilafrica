package boundaries

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"
)

// transientError marks a load failure whose cause was the network or the
// server rather than the file: the loader records it as transient and retries
// it after BOUNDARY_TRANSIENT_RETRY_MINUTES instead of BOUNDARY_RETRY_HOURS
// (feature-continental-coverage task 5.1 note).
type transientError struct{ err error }

func (e *transientError) Error() string { return e.err.Error() }
func (e *transientError) Unwrap() error { return e.err }

// IsTransient reports whether err is a transient load failure: a download
// timeout, a refused or reset connection, a DNS failure, a body cut off
// mid-download, HTTP 5xx, 429, 408, 403 or 202 (HDX answers 202 while it
// prepares a file), a 404 on a link package_show had just resolved, a
// package_show answer that is not JSON, or a transient database error
// (transientDBError). Everything else
// is deterministic: a checksum mismatch, an archive over the size cap, a
// missing member, a file that does not parse, a refused redirect, any other
// HTTP status, a database constraint or data error.
func IsTransient(err error) bool {
	var te *transientError
	return errors.As(err, &te)
}

// transientStatus: the server, not the file, is the problem. 403 is included
// (review of the HDX re-pin PR): HDX's CDN and its storage answer 403 to a
// blocked or expired request, which the next attempt does not repeat.
func transientStatus(code int) bool {
	return code >= 500 || code == http.StatusTooManyRequests ||
		code == http.StatusRequestTimeout || code == http.StatusAccepted ||
		code == http.StatusForbidden
}

// transientDownloadStatus: a download's status. Besides transientStatus, a
// 404 for a link resolved through package_show moments earlier is
// transient: HDX replaced the resource in between, and the next run
// resolves the new one. A fixed link's 404 (a geoBoundaries snapshot) is
// not: that file is gone.
func transientDownloadStatus(code int, resolved bool) bool {
	return transientStatus(code) || (resolved && code == http.StatusNotFound)
}

// transientNetworkError classifies an error from the HTTP client or from
// reading the body. A refused redirect (ErrInsecureRedirect) is deterministic:
// the same URL redirects the same way next time.
func transientNetworkError(err error) bool {
	if errors.Is(err, ErrInsecureRedirect) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EPIPE) {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr)
}

// dbFailure marks a failed boundary write transient when transientDBError says
// so. Only the transaction's errors go through it: a dropped connection while
// parsing a file cannot happen, and an EOF there means a broken file.
func dbFailure(err error) error {
	if transientDBError(err) {
		return &transientError{err: err}
	}
	return err
}

// transientDBError classifies an error from the boundary transaction.
// Transient, worth the short retry window: a serialization failure (40001), a
// deadlock (40P01), a statement timeout or cancel (57014), a connection
// exception (class 08), the server shutting down or not yet accepting
// connections (57P01, 57P02, 57P03), a failed connect, a timeout, and network
// errors from the pool. Every other server error is deterministic: a
// constraint (class 23) or data (class 22) error fails the same way next time.
func transientDBError(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "40001", "40P01", "57014", "57P01", "57P02", "57P03":
			return true
		}
		return strings.HasPrefix(pgErr.Code, "08")
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) || pgconn.Timeout(err) {
		return true
	}
	return transientNetworkError(err)
}
