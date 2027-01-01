package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"slices"
	"syscall"
)

// Transient reports whether a call that Send or Exec started and that got
// no usable reply may work if it is sent again: the CLI exited non-zero or
// ran past its timeout, or the connection failed or stalled (#825). It is
// false for every refusal (consent, budget, an invalid call, the
// allowlist), a redirect, a tool-use violation, an oversized reply, a
// certificate that does not verify and a canceled context, for a local file
// error even next to a transient one (a call whose result line egress.log
// could not take was sent, and must not be sent again), and for any error
// it does not know. An HTTP status is not an error here: the caller
// reads it from the Reply.
func Transient(err error) bool {
	for _, permanent := range []error{
		ErrNotSent, ErrToolUse, ErrNotAllowed, ErrPlainHTTP, ErrInvalidHost, ErrPrivateAddress,
		ErrRedirect, ErrRedirectNotFollowed, ErrResponseTooLarge, context.Canceled, io.ErrShortWrite,
	} {
		if errors.Is(err, permanent) {
			return false
		}
	}
	if localFailure(err) {
		return false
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

// localFailure reports a file or system-call error anywhere in err's tree
// but inside a network error. syscall.Errno satisfies net.Error, and a
// refused connection wraps one as a full disk does, so the wrapper is what
// tells them apart.
func localFailure(err error) bool {
	switch e := err.(type) { //nolint:errorlint // walks the tree itself
	case *net.OpError, *net.DNSError:
		return false
	case *fs.PathError, *os.LinkError, *os.SyscallError, syscall.Errno:
		return true
	case interface{ Unwrap() error }:
		return localFailure(e.Unwrap())
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(e.Unwrap(), localFailure)
	}
	return false
}
