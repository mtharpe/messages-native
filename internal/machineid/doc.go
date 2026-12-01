// Package machineid derives this machine's binding for the saved session
// (docs/architecture.md §15.1, docs/security.md R-MM-2, F16): HMAC-SHA256
// keyed with config.MachineBindingLabel over the OS machine ID (Linux
// /etc/machine-id, macOS IOPlatformUUID). The raw machine ID is read,
// hashed and dropped: it is never stored, logged or returned.
//
// A random ID kept in preferences would not do: Migration Assistant and
// backups copy preferences along with the keychain.
package machineid
