// Package preview is a view.Backend over internal/fake, for UI work, UI tests
// and screenshots until the real Controller (#6) is wired. It keeps a small
// in-RAM "cache" and a capped window per thread, like the Controller will.
// It never touches the network, the keychain or the disk.
package preview
