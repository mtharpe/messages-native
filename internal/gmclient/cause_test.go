package gmclient

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"

	"messages-native/internal/domain"
)

func TestCauseOf(t *testing.T) {
	dial := &url.Error{Op: "Post", URL: "https://example.invalid", Err: &net.OpError{Op: "dial", Err: errors.New("refused")}}
	dns := &net.DNSError{Err: "no such host", Name: "example.invalid"}
	cert := &url.Error{Op: "Post", Err: x509.UnknownAuthorityError{}}
	server := events.HTTPError{Action: "polling", Resp: &http.Response{StatusCode: http.StatusBadGateway}}
	unauthorized := events.HTTPError{Action: "send", Resp: &http.Response{StatusCode: http.StatusUnauthorized}}
	cases := []struct {
		name string
		err  error
		want domain.ConnCause
	}{
		{"nil", nil, domain.CauseNone},
		{"canceled", context.Canceled, domain.CauseNone},
		{"dial", fmt.Errorf("listen: %w", dial), domain.CauseNetwork},
		{"dns", dns, domain.CauseNetwork},
		{"timeout", context.DeadlineExceeded, domain.CauseNetwork},
		{"certificate", cert, domain.CauseNetwork},
		{"http 502", server, domain.CauseServer},
		{"http 401", unauthorized, domain.CauseAuth},
		{"credentials", events.ErrInvalidCredentials, domain.CauseAuth},
		{"unknown", errBoom, domain.CauseServer},
	}
	for _, tc := range cases {
		if got := causeOf(tc.err); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestCauseOnEvents(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.push(&events.ListenTemporaryError{Error: &net.DNSError{Err: "no such host"}})
	got := awaitEvent(t, c, isState(domain.StateReconnecting)).(domain.ConnStateChanged)
	if got.Cause != domain.CauseNetwork {
		t.Fatalf("temporary network error: cause %s", got.Cause)
	}
	ph.push(&events.ListenRecovered{})
	if got := awaitEvent(t, c, isState(domain.StateReady)).(domain.ConnStateChanged); got.Cause != domain.CauseNone {
		t.Fatalf("recovered: cause %s", got.Cause)
	}
	ph.push(&events.PhoneNotResponding{})
	if got := awaitEvent(t, c, isState(domain.StatePhoneOffline)).(domain.ConnStateChanged); got.Cause != domain.CauseNone {
		t.Fatalf("phone offline is not a network cause: %s", got.Cause)
	}
	ph.push(&events.ListenFatalError{Error: events.ErrInvalidCredentials})
	if got := awaitEvent(t, c, isState(domain.StateUnpaired)).(domain.ConnStateChanged); got.Cause != domain.CauseAuth {
		t.Fatalf("fatal auth: cause %s", got.Cause)
	}
}

func TestConnectNetworkFailureCause(t *testing.T) {
	ph := newPhone()
	ph.connectErr = &net.OpError{Op: "dial", Err: errors.New("unreachable")}
	c := newTestClient(ph, Options{Session: domain.SessionData(canaryToken)})
	defer c.Close()
	_ = c.Connect(context.Background())
	if got := awaitEvent(t, c, isState(domain.StateError)).(domain.ConnStateChanged); got.Cause != domain.CauseNetwork {
		t.Fatalf("Connect dial failure: cause %s", got.Cause)
	}
}
