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
	accounts := keychainAccounts(binding)
	if os.Args[1] == "accounts" {
		for _, account := range accounts {
			fmt.Println(account)
		}
		return
	}
	labels := []string{"bound session", "bound cache-key", "legacy session", "legacy cache-key"}
	nonempty := false
	for i, account := range accounts {
		bytes, err := countEntry(keyring.Get, account)
		if err != nil {
			fmt.Fprintln(os.Stderr, "keychain lookup unavailable (stop)")
			os.Exit(1)
		}
		fmt.Printf("keychain entry '%s': %d bytes\n", labels[i], bytes)
		nonempty = nonempty || bytes != 0
	}
	if os.Args[1] == "empty" && nonempty {
		fmt.Fprintln(os.Stderr, "keychain entries remain (stop)")
		os.Exit(1)
	}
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
