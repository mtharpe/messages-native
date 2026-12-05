package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// R-GA-10, disk and panic half (#39 L1): canary cookies driven through a
// Gaia pairing must reach the keychain stand-in and nothing else, not a file
// under the app's data, config, cache or temp directories, not the logs, and
// not a panic's output.

// gaiaDiskCanaries are fake values only. Each holds '/', '+' and '=' so its
// URL and base64 forms differ from the raw one (real values carry them too).
var gaiaDiskCanaries = map[string]string{
	"SID": "CANARY-GAIA-SID/1+a=", "HSID": "CANARY-GAIA-HSID/2+b=", "SSID": "CANARY-GAIA-SSID/3+c=",
	"OSID": "CANARY-GAIA-OSID/4+d=", "APISID": "CANARY-GAIA-APISID/5+e=", "SAPISID": "CANARY-GAIA-SAPISID/6+f=",
	"__Secure-1PSIDTS": "CANARY-GAIA-PSIDTS/7+g=",
}

// gaiaDroppedCanary is pasted but not allow-listed: it must go nowhere.
const gaiaDroppedCanary = "CANARY-GAIA-NID/8+h="

func gaiaDiskPaste() []byte {
	parts := []string{"NID=" + gaiaDroppedCanary}
	for _, name := range config.GaiaCookieNames() {
		parts = append(parts, name+"="+gaiaDiskCanaries[name])
	}
	return []byte("curl 'https://messages.google.com/web/config' -H 'Cookie: " + strings.Join(parts, "; ") + "'")
}

// allGaiaCanaries is every value to look for, the dropped one included.
func allGaiaCanaries() map[string]string {
	all := map[string]string{"NID (dropped)": gaiaDroppedCanary}
	for name, value := range gaiaDiskCanaries {
		all[name] = value
	}
	return all
}

// gaiaSessionBlob is what gmclient saves for a Gaia session: AuthData with
// the jar inside (ADR §14.4), here with the canary values.
func gaiaSessionBlob(t *testing.T) []byte {
	t.Helper()
	blob, err := json.Marshal(map[string]any{"dest_reg_id": "16fd2706-8baf-433b-82eb-8c7fada847da", "cookies": gaiaDiskCanaries})
	must(t, err)
	return blob
}

// appDirs points every directory the app or a library may write to at a
// fresh root: home, XDG data/config/cache/state/runtime and temp.
func appDirs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for env, sub := range map[string]string{
		"HOME": "home", "XDG_DATA_HOME": "data", "XDG_CONFIG_HOME": "config", "XDG_CACHE_HOME": "cache",
		"XDG_STATE_HOME": "state", "XDG_RUNTIME_DIR": "runtime", "TMPDIR": "tmp",
	} {
		dir := filepath.Join(root, sub)
		must(t, os.MkdirAll(dir, 0o700))
		t.Setenv(env, dir)
	}
	return root
}

// captureOutput sends this process's stdout and stderr to a file under root
// until the returned func runs, so log lines are scanned with the files.
func captureOutput(t *testing.T, root string) (restore func()) {
	t.Helper()
	f, err := os.Create(filepath.Join(root, "process-output.log"))
	must(t, err)
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = f, f
	return func() {
		os.Stdout, os.Stderr = stdout, stderr
		_ = f.Close()
	}
}

func TestGaiaCookiesNeverReachDiskOrOutput(t *testing.T) {
	root := appDirs(t)
	restore := captureOutput(t, root)
	defer restore()

	h := newHarness(t)
	h.dir = filepath.Join(root, "cache", config.CacheDirName)
	blob := gaiaSessionBlob(t)
	plain := h.newSpy
	h.newSpy = func(paired bool) *spyMessenger {
		spy := plain(paired)
		spy.pairedBlob = blob
		return spy
	}
	c := h.start()
	h.spy.FailNextGaiaPairing(domain.ErrWrongEmoji) // the kept-cookies path
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaDiskPaste())
	must(t, err)
	drain(t, updates)
	updates, err = c.RetryGaiaPairing(context.Background())
	must(t, err)
	drain(t, updates)
	h.waitReady()
	eventually(t, "the Gaia session saved", func() bool { return bytes.Equal(h.secrets.saved(), blob) })
	h.stop()
	if !bytes.Contains(h.secrets.saved(), []byte(gaiaDiskCanaries["SID"])) {
		t.Fatal("the keychain stand-in does not hold the canaries: the scan would prove nothing")
	}
	if _, err := os.Stat(filepath.Join(h.dir, "cache.db")); err != nil {
		t.Fatalf("cache.db was not written under the scanned root: %v", err)
	}
	scanAppDirs(t, root, "paired, after quit")

	c = h.start() // a launch restores the session from the keychain, paused
	c.UseHere()
	h.waitReady()
	c.Logout()
	eventually(t, "logged out", func() bool { return !c.Status().Paired })
	h.stop()
	restore()
	scanAppDirs(t, root, "after logout")
}

func scanAppDirs(t *testing.T, root, when string) {
	t.Helper()
	leaks, files := scanTree(t, root, allGaiaCanaries())
	failOnLeaks(t, leaks)
	t.Logf("%s: scanned %d files under data, config, cache, state, runtime, temp and the process output", when, files)
}

// panicChildEnv makes the test binary run the panicking child instead.
const panicChildEnv = "MESSAGES_NATIVE_GAIA_PANIC_CHILD"

// The child holds the pasted cookies in the Controller, then dies of an
// unrecovered panic whose value formats them every way fmt can, with every
// goroutine's stack printed. The parent scans that output and the child's
// directories.
func TestGaiaPanicOutputCarriesNoCookie(t *testing.T) {
	if os.Getenv(panicChildEnv) == "1" {
		gaiaPanicChild(t)
		return
	}
	root := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestGaiaPanicOutputCarriesNoCookie$", "-test.count=1")
	cmd.Env = append(os.Environ(), panicChildEnv+"=1", "GOTRACEBACK=all", "XDG_CACHE_HOME="+root, "TMPDIR="+root, "HOME="+root)
	out, err := cmd.CombinedOutput()
	t.Logf("child output %d bytes", len(out))
	if err == nil || !bytes.Contains(out, []byte("panic: forced panic while Gaia cookies are held")) {
		t.Fatalf("the child did not die of the forced panic (err %v, %d bytes of output)", err, len(out))
	}
	failOnLeaks(t, findCanaries("panic output", out, allGaiaCanaries()))
	leaks, _ := scanTree(t, root, allGaiaCanaries())
	failOnLeaks(t, leaks)
}

func gaiaPanicChild(t *testing.T) {
	h := newHarness(t)
	slowPairing(h) // the attempt waits, so the Controller holds the cookies
	c := h.start()
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaDiskPaste())
	must(t, err)
	next(t, updates)
	c.gaia.mu.Lock()
	held := c.gaia.cookies
	c.gaia.mu.Unlock()
	go func() {
		panic(fmt.Errorf("forced panic while Gaia cookies are held: %v %+v %#v %s %q", held, held, held, held, held))
	}()
	select {} // the panic ends the process
}
