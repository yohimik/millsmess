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
	for _, bad := range []string{"", "{}", strings.Replace(pair, eu, us, 1), strings.Replace(pair, "private-us", "", 1), strings.Replace(pair, "wss", "http", 1), strings.Replace(pair, "eu", "", 1), strings.Replace(pair, "eu", "other", 1)} {
		if _, _, err := ParseDirectory(bad, "us"); err == nil {
			t.Fatal(bad)
		}
	}
	d, endpoint, err := ParseDirectory(pair, "us")
	if err != nil || d.Default != "eu" || endpoint != "http://private-us" {
		t.Fatal(d, err)
	}
	w := httptest.NewRecorder()
	d.Public()(w, nil)
	if strings.Contains(w.Body.String(), "private") || !strings.Contains(w.Body.String(), "public-eu") {
		t.Fatal(w.Body)
	}
	d, _, err = ParseDirectory(`{"directoryRevision":1,"regions":[`+us+"]}", "us")
	if err != nil || d.Default != "us" {
		t.Fatal(err)
	}
}
