package main

import (
	"regexp"
	"strings"
)

var localSuffix = regexp.MustCompile(`(?i)\b([KW][A-Z]{2,3})[- ]?(?:DT|TV)\s*([1-9][0-9]*)?\b`)
var digitalNumber = regexp.MustCompile(`\b[0-9]{1,3}[.]([2-9]|[1-9][0-9]+)\b`)
var localNumber = regexp.MustCompile(`\b[1-9][0-9]?\b`)

// A callsign alone is insufficient: digital subchannels can carry other networks.
func localIdentity(s Source, market string, home map[string]string) (string, string) {
	n := strings.ToUpper(fold(s.Name))
	if market == "" || localSubservice.MatchString(normal(n)) || shift.MatchString(n) {
		return "", ""
	}
	call := studioCall(n)
	net := affiliateNetwork(s, call)
	if net == "" {
		return "", ""
	}
	if call == "" && sourceInMarket(s, "", market) {
		call = home[net]
	}
	if call == "" || stations[call].Name != market {
		return "", ""
	}
	sub := ""
	for _, v := range []string{n, strings.ToUpper(s.TVG)} {
		if m := stationSubchannel.FindStringSubmatch(v); len(m) > 0 {
			sub = m[2]
		}
		if m := digitalNumber.FindStringSubmatch(v); len(m) > 0 {
			sub = m[1]
		}
		if m := localSuffix.FindStringSubmatch(v); len(m) > 0 && m[2] != "" && m[2] != "1" {
			sub = m[2]
		}
	}
	if sub != "" && net == stations[call].Network {
		return "", ""
	}
	label := net + " · " + call
	// Providers sometimes omit the digital suffix from a network-specific label.
	if call == "WEEK" && sub == "" {
		switch net {
		case "ABC":
			sub = "2"
		case "CW":
			sub = "3"
		}
	}
	if call == "WEEK" {
		label += " 25"
	} else if num := localNumber.FindString(normalizedName(n)); num != "" {
		label += " " + num
	}
	if sub != "" {
		label += " (DT" + sub + ")"
	}
	return call + ":" + net + ":" + sub, label
}

var numberedCall = regexp.MustCompile(`\b([KW][A-Z]{2,3})\s*[(#]?\s*[1-9][0-9]?\b`)

func studioCall(n string) string {
	n = strings.ToUpper(n)
	if m := localSuffix.FindStringSubmatch(n); len(m) > 0 && stations[m[1]].Name != "" {
		return m[1]
	}
	if c := station(n); c != "" {
		return c
	}
	if m := numberedCall.FindStringSubmatch(n); len(m) > 0 && stations[m[1]].Name != "" {
		return m[1]
	}
	return ""
}

// Carry draft decisions forward when formerly separate rows collapse.
func (i *studioIndex) restoreChoices() {
	for old, id := range i.aliases {
		if old == id {
			continue
		}
		if v := i.draft.Routes[old]; v != "" {
			if current := i.draft.Routes[id]; current != "" && current != v {
				v = "Review"
			}
			i.draft.Routes[id] = v
			delete(i.draft.Routes, old)
		}
	}
}
