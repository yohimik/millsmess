package inspector

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestSite(t *testing.T) {
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Error("forwarded browser credentials or query")
		}
		w.Write([]byte(r.URL.Path))
	}))
	defer b.Close()
	u, _ := url.Parse(b.URL + "/bucket")
	for path, want := range map[string]string{"/": "index.html", "/00ABCDEFGH": "index.html", "/01ABCDEFGH": "index.html", "/assets/app.js": "assets/app.js"} {
		r := httptest.NewRequest("GET", path+"?ignored=1", nil)
		r.Header.Set("Authorization", "Bearer private")
		r.Header.Set("Cookie", "private")
		w := httptest.NewRecorder()
		site(u).ServeHTTP(w, r)
		if w.Body.String() != "/bucket/"+want {
			t.Fatal(w.Body)
		}
	}
}
