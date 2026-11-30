package avatar

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// R-IN-5: never the global decoder registry, never Fyne, never the network.
var forbiddenInPackage = regexp.MustCompile(`image\.Decode(Config)?\(|image\.RegisterFormat|"fyne\.io/|"net(/|")`)

func TestSourceAvoidsGlobalDecoderFyneAndNetwork(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if m := forbiddenInPackage.Find(src); m != nil {
			t.Errorf("%s uses %q (R-IN-5)", name, m)
		}
	}
}
