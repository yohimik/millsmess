package regions

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDirectory(t *testing.T) {
	us := `{"regionId":"us","inspectorAddress":"http://private-us","socketAddresses":["/us/"]}`
	eu := `{"regionId":"eu","inspectorAddress":"http://private-eu","socketAddresses":["wss://public-eu/play"]}`
	pair := `{"directoryRevision":3,"defaultId":"eu","regions":[` + us + "," + eu + "]}"
	for _, bad := range []string{"", "{}", strings.Replace(pair, eu, us, 1), strings.Replace(pair, `"defaultId":"eu"`, `"defaultId":"unknown"`, 1), strings.Replace(pair, "wss", "http", 1), strings.Replace(pair, "eu", "", 1), strings.Replace(pair, "eu", "other", 1)} {
		if _, err := ParseDirectory(bad); err == nil {
			t.Fatal(bad)
		}
	}
	d, err := ParseDirectory(pair)
	if err != nil || d.Default != "eu" {
		t.Fatal(d, err)
	}
	w := httptest.NewRecorder()
	d.Public()(w, nil)
	if strings.Contains(w.Body.String(), "private") || !strings.Contains(w.Body.String(), "public-eu") {
		t.Fatal(w.Body)
	}
	d, err = ParseDirectory(`{"directoryRevision":1,"regions":[` + us + "]}")
	if err != nil || d.Default != "us" {
		t.Fatal(err)
	}
}
