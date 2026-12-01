package config

// GoogleMessagesHosts returns a copy of the only hosts gmclient's transport lets libgm reach,
// over HTTPS only (docs/security.md R-GA-5, ADR §14.5): the hosts libgm
// v0.2611.0 uses for pairing and messaging (pkg/libgm/util). Re-check this list
// on every libgm upgrade (R-SC-1): a new endpoint fails closed until added.
func GoogleMessagesHosts() []string {
	hosts := googleMessagesHosts
	return hosts[:]
}

var googleMessagesHosts = [...]string{
	"messages.google.com",
	"instantmessaging-pa.googleapis.com",
	"instantmessaging-pa.clients6.google.com",
}
