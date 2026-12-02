package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestHardeningFailureStopsBeforeSensitiveStartup(t *testing.T) {
	const secret = "CANARY-SECRET-SESSION-DATA"
	var output bytes.Buffer
	started := false
	code := runWithHardening(
		func() error { return errors.New(secret) },
		func() int { started = true; return 0 },
		&output,
	)
	if code == 0 || started {
		t.Fatalf("hardening failure continued: exit=%d startupCalled=%v", code, started)
	}
	if got := output.String(); got != "cannot start: process hardening failed\n" || strings.Contains(got, secret) {
		t.Fatalf("failure output was not fixed and redacted: %q", got)
	}
}

func TestHardeningSuccessStartsApp(t *testing.T) {
	var output bytes.Buffer
	started := false
	code := runWithHardening(
		func() error { return nil },
		func() int { started = true; return 0 },
		&output,
	)
	if code != 0 || !started || output.Len() != 0 {
		t.Fatalf("successful hardening: exit=%d startupCalled=%v output=%q", code, started, output.String())
	}
}
