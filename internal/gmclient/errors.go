package gmclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"

	"messages-native/internal/domain"
)

// errorClass is a short, content-free name for an error (R-LG-2).
type errorClass string

const (
	classCanceled   errorClass = "canceled"
	classTimeout    errorClass = "timeout"
	classNetwork    errorClass = "network"
	classNotFound   errorClass = "not found"
	classRevoked    errorClass = "session revoked"
	classHTTPStatus errorClass = "http status"
	classProtocol   errorClass = "protocol"
)

// isSessionFatal reports whether err means the pairing is gone for good:
// the delete matrix of docs/architecture.md §7, as libgm v0.2611.0 can report
// it (the same checks as the bridge at that version). Later libgm releases
// add "keys rejected" and "permission denied" errors; add them on upgrade.
func isSessionFatal(err error) bool {
	if errors.Is(err, events.ErrInvalidCredentials) ||
		errors.Is(err, events.ErrRequestedEntityNotFound) {
		return true
	}
	var httpErr events.HTTPError
	if errors.As(err, &httpErr) && httpErr.Resp != nil {
		code := httpErr.Resp.StatusCode
		return httpErr.Action == "polling" && (code == http.StatusUnauthorized || code == http.StatusForbidden)
	}
	return false
}

// classify names an error without its text, which can quote response bodies.
func classify(err error) errorClass {
	var netErr net.Error
	var httpErr events.HTTPError
	switch {
	case errors.Is(err, context.Canceled):
		return classCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return classTimeout
	case isSessionFatal(err):
		return classRevoked
	case errors.As(err, &httpErr):
		return classHTTPStatus
	case isNetworkError(err) || errors.As(err, &netErr):
		return classNetwork
	default:
		return classProtocol
	}
}

// causeOf maps an error to the failure cause the UI shows.
func causeOf(err error) domain.ConnCause {
	if err == nil || errors.Is(err, context.Canceled) {
		return domain.CauseNone
	}
	if isSessionFatal(err) {
		return domain.CauseAuth
	}
	var httpErr events.HTTPError
	if errors.As(err, &httpErr) {
		if httpErr.Resp != nil && (httpErr.Resp.StatusCode == http.StatusUnauthorized || httpErr.Resp.StatusCode == http.StatusForbidden) {
			return domain.CauseAuth
		}
		return domain.CauseServer
	}
	if isNetworkError(err) {
		return domain.CauseNetwork
	}
	return domain.CauseServer
}

// isNetworkError: this computer could not reach the server (DNS, dial,
// timeout, TLS handshake or certificate failure).
func isNetworkError(err error) bool {
	var netErr net.Error
	var certErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) ||
		errors.As(err, &certErr) || errors.As(err, &recordErr) ||
		errors.As(err, &unknownAuthority) || errors.As(err, &hostnameErr)
}

// wrapErr turns a libgm error into a domain error that carries only the
// error class. Context errors are returned as is, for errors.Is checks.
func wrapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if isSessionFatal(err) {
		return domain.ErrSessionRevoked
	}
	return fmt.Errorf("%w (%s)", domain.ErrProtocol, classify(err))
}
