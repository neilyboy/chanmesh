package main

import (
	"net/url"
	"strings"
)

type suiteLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// suiteLinks reads optional sibling apps for the Workspace switcher from
// SUITE_LINKS, written as "Dashboard=http://server.lan/,Renewals=http://server.lan:8010/".
func suiteLinks(raw string) []suiteLink {
	out := []suiteLink{}
	for _, item := range strings.Split(raw, ",") {
		name, address, ok := strings.Cut(item, "=")
		name, address = strings.TrimSpace(name), strings.TrimSpace(address)
		u, err := url.Parse(address)
		if !ok || name == "" || len(name) > 40 || len(address) > 300 || err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		out = append(out, suiteLink{name, u.String()})
		if len(out) == 12 {
			break
		}
	}
	return out
}
