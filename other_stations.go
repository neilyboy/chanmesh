package main

import (
	"regexp"
	"strings"
)

var stationToken = regexp.MustCompile(`\b[KW][A-Z]{2,3}\b`)
var myLabel = regexp.MustCompile(`(?i)^(?:US[A]?\s*:?\s+)?MY(?:NET)?(?:\s+([0-9]+))?\s+\(([KW][A-Z]{2,3})\)\s*(.*)$`)
var indLabel = regexp.MustCompile(`(?i)^([a-z]{2})\s*\|\s*([^|]+?)\s*\|\s*IND[- ]([a-z]{3,4})$`)
var ignorePlace = regexp.MustCompile(`(?i)\bhong kong\b`)

func stationCountry(group string) string {
	g := normal(group) + " "
	switch {
	case strings.HasPrefix(g, "new zealand "), strings.HasPrefix(g, "nz "):
		return "New Zealand"
	case strings.HasPrefix(g, "canadian "), strings.HasPrefix(g, "canada "):
		return "Canada"
	case strings.HasPrefix(g, "ca "):
		return "CA"
	}
	return ""
}

func marketCode(place string) string {
	for code, state := range states {
		if strings.EqualFold(place, state) {
			return strings.ToUpper(code)
		}
	}
	if _, suffix, ok := strings.Cut(place, ", "); ok && states[strings.ToLower(suffix)] != "" {
		return strings.ToUpper(suffix)
	}
	code, key := "", marketText(place)
	for _, a := range nationalMarkets.aliases {
		if a.state != "" && a.text == key && states[a.state] != "" {
			if code != "" && code != a.state {
				return ""
			}
			code = a.state
		}
	}
	return strings.ToUpper(code)
}

// Only the display projection sees this review. Never touch source pools,
// entitlement categories, guide identity or the stream engine.
func reviewOtherStation(c Channel, folder, name string) (string, string) {
	if len(c.Sources) == 0 {
		return folder, name
	}
	canada, nz, explicit := true, true, false
	for _, s := range c.Sources {
		country := stationCountry(s.Group)
		explicit = explicit || country == "Canada"
		canada = canada && (country == "Canada" || country == "CA")
		nz = nz && country == "New Zealand"
	}
	if canada && explicit {
		return "Canada", c.Name
	}
	if nz {
		return "New Zealand", c.Name
	}
	if len(c.Sources) == 1 {
		s := c.Sources[0]
		group := normal(s.Group)
		if strings.HasPrefix(strings.ToLower(s.Name), "plex:") && strings.Contains(group, "plex") {
			return "STREAMING | PLEX", s.Name
		}
		if strings.HasPrefix(strings.ToLower(s.Name), "tubi:") && strings.Contains(group, "tubi") {
			return "STREAMING | TUBI", s.Name
		}
		if ignorePlace.MatchString(s.Name) && strings.Contains(group, "international") {
			return "International", s.Name
		}
		if m := indLabel.FindStringSubmatch(s.Name); len(m) > 0 && states[strings.ToLower(m[1])] != "" {
			return folder, strings.ToUpper(m[1]) + " | " + m[2] + " · " + strings.ToUpper(m[3]) + " (Independent)"
		}
	}
	if m := usStation.FindStringSubmatch(strings.ToUpper(c.Name)); len(m) > 0 && states[strings.ToLower(m[2])] != "" {
		providers := map[string]bool{}
		for _, src := range c.Sources {
			same := false
			for _, token := range stationToken.FindAllString(strings.ToUpper(src.Name), -1) {
				if token == m[4] {
					same = true
				}
			}
			if !same {
				return folder, "Mixed sources | " + m[4] + " · " + m[3]
			}
			if src.Provider != "" && strings.EqualFold(localNetwork.FindString(src.Name), m[1]) {
				providers[src.Provider] = true
			}
		}
		if m[1] != "MYNET" && len(providers) >= 2 {
			return nationalFolder + m[1], m[2] + " | " + m[3] + " · " + m[4]
		}
		if m[1] == "MYNET" {
			return folder, m[2] + " | " + m[3] + " · " + m[4] + " (My)"
		}
	}
	for _, s := range c.Sources {
		if m := myLabel.FindStringSubmatch(s.Name); len(m) > 0 {
			call, place := strings.ToUpper(m[2]), strings.TrimSpace(m[3])
			code := marketCode(place)
			if st := stations[call]; st.State != "" {
				code = st.State
				if place == "" || states[strings.ToLower(code)] == place {
					place = st.Name
				}
			}
			if code != "" {
				place = strings.TrimSuffix(place, ", "+code)
			}
			if place == "" {
				place = "Market unknown"
			}
			if code != "" && !strings.EqualFold(states[strings.ToLower(code)], place) {
				place = code + " | " + place
			} else if code != "" {
				place = code
			}
			return folder, place + " · " + call + " (" + strings.TrimSpace("My "+m[1]) + ")"
		}
	}
	return refineOther(c, folder, name)
}
