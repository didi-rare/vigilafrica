package boundaries

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"syscall"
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
// mid-download, or HTTP 5xx, 429, 408 or 202 (HDX answers 202 while it
// prepares a file). Everything else is deterministic: a checksum mismatch, an
// archive over the size cap, a missing member, a file that does not parse, a
// refused redirect, any other HTTP status, a database error.
func IsTransient(err error) bool {
	var te *transientError
	return errors.As(err, &te)
}

// transientStatus: the server, not the file, is the problem.
func transientStatus(code int) bool {
	return code >= 500 || code == http.StatusTooManyRequests ||
		code == http.StatusRequestTimeout || code == http.StatusAccepted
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
