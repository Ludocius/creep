package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/url"
)

// Transient reports whether a call that Send or Exec started and that got
// no usable reply may work if it is sent again: the CLI exited non-zero or
// ran past its timeout, or the connection failed or stalled (#825). It is
// false for every refusal (consent, budget, an invalid call, the
// allowlist), a redirect, a tool-use violation, an oversized reply, a
// certificate that does not verify and a canceled context, and for any
// error it does not know. An HTTP status is not an error here: the caller
// reads it from the Reply.
func Transient(err error) bool {
	for _, permanent := range []error{
		ErrNotSent, ErrToolUse, ErrNotAllowed, ErrPlainHTTP, ErrInvalidHost, ErrPrivateAddress,
		ErrRedirect, ErrRedirectNotFollowed, ErrResponseTooLarge, context.Canceled,
	} {
		if errors.Is(err, permanent) {
			return false
		}
	}
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return false
	}
	for _, transient := range []error{ErrCommandFailed, ErrCommandTimeout, ErrNoReply, ErrResponseStalled, io.EOF, io.ErrUnexpectedEOF} {
		if errors.Is(err, transient) {
			return true
		}
	}
	// http.Client wraps every failed exchange in a *url.Error; a reply body
	// cut mid-read is a bare net.Error.
	var exchange *url.Error
	var network net.Error
	return errors.As(err, &exchange) || errors.As(err, &network)
}
