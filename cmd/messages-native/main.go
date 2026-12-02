// Command messages-native is a native Google Messages client for Linux and macOS.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"messages-native/internal/app"
	"messages-native/internal/domain"
	"messages-native/internal/gmclient"
	"messages-native/internal/harden"
	"messages-native/internal/machineid"
	"messages-native/internal/memtrim"
	"messages-native/internal/session"
	"messages-native/internal/ui"
)

func main() { os.Exit(run()) }

// run wires the app (docs/architecture.md §5, ADR §6 order): hardening, the
// single-instance lock, the memory limit, then the Controller under the UI.
func run() int {
	useFake := flag.Bool("fake", false, "run on the in-memory fake backend: no network, keychain or real cache (development)")
	flag.Parse()
	return runWithHardening(harden.Apply, func() int { return startApp(*useFake) }, os.Stderr)
}

// runWithHardening is the boundary before lock, keychain, Controller and UI
// initialization. start is called only after the mandatory OS gates pass.
func runWithHardening(apply func() error, start func() int, output io.Writer) int {
	if apply() != nil {
		fmt.Fprintln(output, "cannot start: process hardening failed")
		return 1
	}
	return start()
}

func startApp(useFake bool) int {
	if !useFake {
		lock, err := harden.LockInstance()
		switch {
		case errors.Is(err, harden.ErrAlreadyRunning):
			fmt.Fprintln(os.Stderr, "Messages Native is already running.")
			return 1
		case err != nil: // two clients would race on the session (R-PR-3)
			fmt.Fprintln(os.Stderr, "cannot take the single-instance lock:", err)
			return 1
		}
		defer func() { _ = lock.Release() }()
	}
	memtrim.Apply() // memory limit and GC percent (ADR §11.7, #25)

	deps, cleanup, err := buildDeps(useFake)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot start:", err)
		return 1
	}
	defer cleanup()
	ctrl := app.New(deps)
	ctrl.Start()
	defer func() { _ = ctrl.Close() }()
	ui.RunWith(ctrl)
	return 0
}

func buildDeps(useFake bool) (app.Deps, func(), error) {
	if useFake {
		return fakeDeps()
	}
	binding, _ := machineid.Binding() // none: unbound, as before (R-MM-2)
	return app.Deps{
		NewMessenger: func(s domain.SessionData) domain.Messenger {
			return gmclient.New(gmclient.Options{Session: s})
		},
		Sessions:  session.NewKeyringSecretStore(binding),
		CacheKeys: session.NewKeyringCacheKeyStore(binding),
	}, func() {}, nil
}
