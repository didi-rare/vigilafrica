package boundaries

import (
	"net/url"
	"regexp"
	"strings"
)

// Download errors can carry URLs that are credentials in their own right: HDX
// redirects to a pre-signed S3 URL whose query holds a temporary access key,
// security token and signature, and *url.Error puts that URL in its text. A
// failure's text is logged and stored in boundary_sources.last_error, so every
// URL in it is cut to scheme, host and path first.

// urlInTextRe finds URLs in error text. A URL ends at whitespace or at a quote
// or angle bracket, which is how net/http and fmt delimit them.
var urlInTextRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.\-]*://[^\s"'<>]+`)

// redactURL drops the userinfo, query and fragment of one URL.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		// Not parsable: cut at the first '?' or '#', and drop anything that
		// looks like userinfo before the host.
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			raw = raw[:i]
		}
		if scheme, rest, ok := strings.Cut(raw, "://"); ok {
			host, path, _ := strings.Cut(rest, "/")
			if at := strings.LastIndex(host, "@"); at >= 0 {
				host = host[at+1:]
			}
			raw = scheme + "://" + host
			if path != "" {
				raw += "/" + path
			}
		}
		return raw
	}
	u.User = nil
	u.RawQuery, u.ForceQuery = "", false
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}

// redactURLsInText redacts every URL found in s.
func redactURLsInText(s string) string {
	return urlInTextRe.ReplaceAllStringFunc(s, redactURL)
}

// redactedError carries a redacted message and the original error, so
// errors.Is and errors.As still reach the cause (a timeout, ErrInsecureRedirect,
// *url.Error). Only Error() is redacted: a caller that unwraps to the
// *url.Error and prints that gets the raw URL, so failure text must always be
// taken from the redacted error.
type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// redactErr returns err with every URL in its text redacted; err itself when
// there was nothing to redact.
func redactErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	red := redactURLsInText(msg)
	if red == msg {
		return err
	}
	return &redactedError{msg: red, err: err}
}
