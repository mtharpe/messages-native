package domain_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"messages-native/internal/domain"
)

const cookieCanary = "CANARY-SID-domain"

func TestGoogleCookiesNeverFormatTheirValues(t *testing.T) {
	cookies := domain.NewGoogleCookies(map[string]string{"SID": cookieCanary})
	holder := struct{ C domain.GoogleCookies }{cookies}
	outputs := []string{
		fmt.Sprint(cookies), fmt.Sprintf("%v %+v %#v %s %q %x", cookies, cookies, cookies, cookies, cookies, cookies),
		fmt.Sprintf("%v %+v %#v", holder, holder, holder), cookies.String(), cookies.GoString(),
	}
	encoded, err := json.Marshal(holder)
	if err != nil {
		t.Fatal(err)
	}
	outputs = append(outputs, string(encoded))
	for _, out := range outputs {
		if strings.Contains(out, cookieCanary) {
			t.Fatalf("cookie value leaked: %s", out)
		}
	}
}

func TestGoogleCookiesRevealLenAndClear(t *testing.T) {
	m := map[string]string{"SID": cookieCanary, "HSID": "x"}
	cookies := domain.NewGoogleCookies(m)
	if cookies.Len() != 2 || cookies.Reveal()["SID"] != cookieCanary {
		t.Fatal("Reveal or Len wrong")
	}
	cookies.Clear()
	if cookies.Len() != 0 || cookies.Reveal() != nil || len(m) != 0 {
		t.Fatal("Clear must empty the shared map and drop it")
	}
	var zero domain.GoogleCookies
	zero.Clear() // safe on the zero value
}
