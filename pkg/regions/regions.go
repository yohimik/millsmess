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
	ID        string   `json:"regionId"`
	Inspector string   `json:"inspectorAddress,omitempty"`
	Sockets   []string `json:"socketAddresses"`
}

type Directory struct {
	Default  string  `json:"defaultId"`
	Revision int     `json:"directoryRevision"`
	Regions  []Entry `json:"regions"`
}

func ParseDirectory(raw, local string) (Directory, string, error) {
	var d Directory
	invalid := errors.New("invalid REGION_DIRECTORY or REGION")
	if json.Unmarshal([]byte(raw), &d) != nil || d.Revision < 1 {
		return Directory{}, "", invalid
	}
	if len(d.Regions) == 1 && d.Default == "" {
		d.Default = d.Regions[0].ID
	}
	addresses := map[string]string{}
	for _, entry := range d.Regions {
		address, err := url.Parse(entry.Inspector)
		if (entry.ID != "us" && entry.ID != "eu") || addresses[entry.ID] != "" || err != nil || address.Host == "" || address.User != nil || (address.Scheme != "http" && address.Scheme != "https") || len(entry.Sockets) == 0 {
			return Directory{}, "", invalid
		}
		for _, s := range entry.Sockets {
			u, err := url.Parse(s)
			if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !(strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") || u.Scheme == "wss" && u.Hostname() != "") {
				return Directory{}, "", invalid
			}
		}
		addresses[entry.ID] = entry.Inspector
	}
	if addresses[d.Default] == "" || addresses[local] == "" {
		return Directory{}, "", invalid
	}
	return d, addresses[local], nil
}

func (d Directory) Public() http.HandlerFunc {
	d.Regions = append([]Entry(nil), d.Regions...)
	for i := range d.Regions {
		d.Regions[i].Inspector = ""
	}
	data, _ := json.Marshal(d)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	}
}
