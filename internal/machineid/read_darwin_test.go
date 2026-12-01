package machineid

import "testing"

func TestPlatformUUIDParsesIoreg(t *testing.T) {
	out := []byte("+-o J314sAP  <class IOPlatformExpertDevice>\n    {\n      \"IOPlatformUUID\" = \"00000000-1111-2222-3333-444444444444\"\n    }\n")
	got, ok := platformUUID(out)
	if !ok || string(got) != "00000000-1111-2222-3333-444444444444" {
		t.Fatalf("got %q", got)
	}
	for _, bad := range []string{"", `"IOPlatformUUID" = "`, `"IOPlatformUUID" = ""`, "no uuid here"} {
		if _, ok := platformUUID([]byte(bad)); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
}
