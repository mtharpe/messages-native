// c2-keychain checks the four keychain entries used by the live C2 test.
// It never prints a stored value. It is a local test tool, not part of the app.
package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"github.com/zalando/go-keyring"

	"messages-native/internal/config"
	"messages-native/internal/harden"
	"messages-native/internal/machineid"
)

const accountTagBytes = 8 // Matches session.boundAccount (R-MM-2).

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "check" && os.Args[1] != "empty" && os.Args[1] != "accounts") {
		fmt.Fprintln(os.Stderr, "usage: c2-keychain check|empty|accounts")
		os.Exit(2)
	}
	binding, ok := machineid.Binding()
	if !ok || len(binding) < accountTagBytes {
		fmt.Fprintln(os.Stderr, "machine binding unavailable (stop)")
		os.Exit(1)
	}
	defer clear(binding)
	lines, failure := runMode(os.Args[1], binding, harden.Apply, keyring.Get)
	for _, line := range lines {
		fmt.Println(line)
	}
	if failure != "" {
		fmt.Fprintln(os.Stderr, failure)
		os.Exit(1)
	}
}

// runMode makes the secret-reading boundary explicit and injectable in tests.
// The accounts mode only derives names; it never opens the keychain.
func runMode(mode string, binding []byte, applyHardening func() error,
	get func(string, string) (string, error)) ([]string, string) {
	accounts := keychainAccounts(binding)
	if mode == "accounts" {
		return accounts, ""
	}
	if applyHardening() != nil {
		return nil, "process hardening unavailable (stop)"
	}
	labels := []string{"bound session", "bound cache-key", "legacy session", "legacy cache-key"}
	lines := make([]string, 0, len(accounts))
	nonempty := false
	for i, account := range accounts {
		bytes, err := countEntry(get, account)
		if err != nil {
			return nil, "keychain lookup unavailable (stop)"
		}
		lines = append(lines, fmt.Sprintf("keychain entry '%s': %d bytes", labels[i], bytes))
		nonempty = nonempty || bytes != 0
	}
	if mode == "empty" && nonempty {
		return lines, "keychain entries remain (stop)"
	}
	return lines, ""
}

func keychainAccounts(binding []byte) []string {
	tag := hex.EncodeToString(binding[:accountTagBytes])
	return []string{
		config.KeychainSessionAccount + "-" + tag,
		config.KeychainCacheKeyAccount + "-" + tag,
		config.KeychainSessionAccount,
		config.KeychainCacheKeyAccount,
	}
}

func countEntry(get func(string, string) (string, error), account string) (int, error) {
	value, err := get(config.KeychainService, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return len(value), nil
}
