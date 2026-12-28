// Package regions validates the installation directory and projects its public view.
package regions

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

type Entry struct {
	ID      string   `json:"regionId"`
	Sockets []string `json:"socketAddresses"`
}

type Directory struct {
	Default  string  `json:"defaultId"`
	Revision int     `json:"directoryRevision"`
	Regions  []Entry `json:"regions"`
}

func ParseDirectory(raw string) (Directory, error) {
	var d Directory
	invalid := errors.New("invalid REGION_DIRECTORY")
	if json.Unmarshal([]byte(raw), &d) != nil || d.Revision < 1 {
		return Directory{}, invalid
	}
	if len(d.Regions) == 1 && d.Default == "" {
		d.Default = d.Regions[0].ID
	}
	seen := map[string]bool{}
	for _, entry := range d.Regions {
		if (entry.ID != "us" && entry.ID != "eu") || seen[entry.ID] || len(entry.Sockets) == 0 {
			return Directory{}, invalid
		}
		for _, s := range entry.Sockets {
			u, err := url.Parse(s)
			if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !(strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") || u.Scheme == "wss" && u.Hostname() != "") {
				return Directory{}, invalid
			}
		}
		seen[entry.ID] = true
	}
	if !seen[d.Default] {
		return Directory{}, invalid
	}
	return d, nil
}

func (d Directory) Public() http.HandlerFunc {
	data, _ := json.Marshal(d)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	}
}
