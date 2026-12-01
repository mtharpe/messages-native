package preview

// SampleCookiePaste is a fake "Copy as cURL" of the config request, for the
// preview tool and tests: every allow-listed cookie, with made-up values.
// It is multi-line, as browsers copy it.
const SampleCookiePaste = "curl 'https://messages.google.com/web/config' \\\n" +
	"  -H 'accept: */*' \\\n" +
	"  -b 'SID=preview-sid; HSID=preview-hsid; SSID=preview-ssid; OSID=preview-osid; " +
	"APISID=preview-apisid; SAPISID=preview-sapisid; __Secure-1PSIDTS=preview-psidts; NID=dropped' \\\n" +
	"  -H 'user-agent: Preview'"

// FailNextGaiaPairing makes the next pairing attempt show its emoji, then
// fail with err (domain.ErrWrongEmoji, ErrPairingTimeout, ErrCookiesRejected...).
func (b *Backend) FailNextGaiaPairing(err error) { b.fake.FailNextGaiaPairing(err) }

// GaiaLoggedOut acts as Google ending the session (R-GA-7): the wipe, then
// Unpaired with CauseAuth.
func (b *Backend) GaiaLoggedOut() { b.fake.GaiaLoggedOut() }
