package inspector

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
)

// Serve only anonymous object requests. Room links boot the same game page.
func site(bucket *url.URL) http.Handler {
	roomPath := regexp.MustCompile("^/(00|01)[A-Z2-7]{8}$")
	return &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		r := p.Out
		r.Header = make(http.Header)
		r.URL.RawQuery = ""
		if r.URL.Path == "/" || roomPath.MatchString(r.URL.Path) {
			r.URL.Path = "/index.html"
			r.URL.RawPath = ""
		}
		p.SetURL(bucket)
	}}
}
