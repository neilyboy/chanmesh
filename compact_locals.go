package main

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

const homeFolder = "LOCALS | HOME"
const nationalFolder = "LOCALS | NATIONALS | "

var virtualNumber = regexp.MustCompile(`\b([1-9][0-9]?)(?:\.([0-9]{1,2}))?\b`)
var pbsStream = regexp.MustCompile(`(?i)\bPBS (Antiques Roadshow|Ken Burns|Retro)\b`)

// Always derive the presentation from the raw sources, not a previously
// formatted name. No provider access, stream routing or identity changes.
func compactLocal(c Channel, market, hint string) (string, string) {
	net, call, state, city, num, sub := "", "", "", "", "", ""
	home, away, conflict, variant := false, false, false, false
	numberConflict := false
	agreeNumber := func(v string) {
		if num != "" && num != v {
			numberConflict = true
			return
		}
		num = v
	}
	agree := func(dst *string, v string) {
		if v == "" {
			return
		}
		if *dst != "" && *dst != v {
			conflict = true
			return
		}
		*dst = v
	}
	if strings.HasPrefix(hint, "LOCALS | ") {
		parts := strings.Split(strings.TrimPrefix(hint, "LOCALS | "), " | ")
		if len(parts) == 2 && parts[0] != "NATIONALS" {
			if parts[0] != "OTHER" {
				net = parts[0]
			}
			if states[strings.ToLower(parts[1])] != "" {
				state = parts[1]
			}
		}
	}
	amazon := len(c.Sources) > 0
	for _, src := range c.Sources {
		if !pbsStream.MatchString(src.Name) || !strings.Contains(strings.ToLower(src.Group+" "+src.Name), "amazon") {
			amazon = false
		}
		k := studioCall(src.Name)
		agree(&call, k)
		agree(&net, affiliateNetwork(src, k))
		if st := stations[k]; st.Name != "" {
			agree(&state, st.State)
			if st.Name == market {
				home = true
			} else {
				away = true
			}
		} else if market != "" && sourceInMarket(src, k, market) {
			home = true
		}
		if qualifiedLocal(src) != "" {
			p := strings.Split(src.Name, "|")
			agree(&state, strings.ToUpper(strings.TrimSpace(p[0])))
			agree(&city, strings.TrimSpace(p[1]))
		}
		if shift.MatchString(src.Name) || localSubservice.MatchString(normal(src.Name)) {
			variant = true
		}
		for _, v := range []string{src.Name, src.TVG} {
			if m := stationSubchannel.FindStringSubmatch(v); len(m) > 0 {
				agree(&sub, m[2])
			}
			if m := digitalNumber.FindStringSubmatch(v); len(m) > 0 {
				agree(&sub, m[1])
			}
		}
		label := stationSubchannel.ReplaceAllString(src.Name, "$1")
		if m := virtualNumber.FindStringSubmatch(label); len(m) > 0 {
			agreeNumber(m[1])
		}
	}
	if amazon && call == "" {
		return "STREAMING | AMAZON", pbsStream.FindString(c.Sources[0].Name)
	}
	if call == "WEEK" {
		num = "25"
		numberConflict = false
		if net == "ABC" {
			agree(&sub, "2")
		}
		if net == "CW" {
			agree(&sub, "3")
		}
	}
	if net == "" || !slices.Contains([]string{"ABC", "CBS", "CW", "FOX", "NBC", "PBS", "ION", "UNIMAS", "UNIVISION", "TELEMUNDO"}, net) {
		net = "OTHER"
	}
	if home && away {
		conflict = true
	}
	folder := nationalFolder + net
	if home && !away && !conflict {
		folder = homeFolder
	}
	if numberConflict {
		num = ""
	}
	if conflict {
		// Keep the original text when providers disagree. An exact published
		// network, or a unanimous catalog category, still identifies the shelf.
		if strings.HasPrefix(hint, "LOCALS | ") {
			parts := strings.Split(hint, " | ")
			if len(parts) == 3 && parts[1] != "NATIONALS" && parts[1] == net {
				return nationalFolder + net, c.Name
			}
		}
		if len(c.Categories) == 1 && c.Categories[0] == nationalLocalPrefix+strings.ToLower(net) {
			return nationalFolder + net, c.Name
		}
		return nationalFolder + "OTHER", c.Name
	}
	if city == "" {
		city = stations[call].Name
	}
	city, _, _ = strings.Cut(city, " (")
	city = strings.TrimSuffix(city, ", "+state)
	detail := call
	if sub != "" {
		if num != "" {
			num += "." + sub
		} else {
			num = "DT" + sub
		}
	}
	if num != "" {
		detail += " " + num
	}
	if call == "" || variant {
		detail = strings.TrimSpace(c.Name)
	}
	if folder == homeFolder {
		if call == "" || variant {
			return folder, detail
		}
		return folder, net + " · " + strings.TrimSpace(num+" "+call)
	}
	if state == "" {
		return folder, "Unlocated | " + c.Name
	}
	if strings.HasPrefix(detail, state+" | ") {
		return folder, detail
	}
	if city != "" {
		detail = city + " · " + detail
	}
	return folder, state + " | " + detail
}

func compactEdition(s *State, base *guideEdition) *guideEdition {
	e := *base
	e.CompactLocals = true
	e.LocalHints = maps.Clone(base.LocalHints)
	if e.LocalHints == nil {
		e.LocalHints = map[int]string{}
	}
	e.Labels = maps.Clone(base.Labels)
	e.Folders = maps.Clone(base.Folders)
	used := map[int]bool{}
	for _, cat := range s.Categories {
		used[cat.Number] = true
	}
	for _, cat := range e.Folders {
		used[cat.Number] = true
	}
	duplicates := map[string][]int{}
	for _, c := range s.Channels {
		if c.Event != nil || c.IdleSlot != nil || s.channelHidden(c) || len(c.Sources) == 0 || slices.Contains(c.Categories, "adult") || slices.ContainsFunc(c.Sources, adultSource) {
			continue
		}
		old, ok := base.Labels[c.ID]
		hint := strings.TrimPrefix(old.Folder, "edition:")
		if ok && old.Signature == editionSignature(c) {
			if base.CompactLocals && strings.HasPrefix(hint, "LOCALS | ") {
				hint = e.LocalHints[c.ID]
				if hint == "" {
					hint = "Local TV"
				}
			}
			if !strings.HasPrefix(hint, "LOCALS | ") && hint != "Local TV" && hint != "Other markets" {
				continue
			}
		} else {
			if !slices.ContainsFunc(c.Categories, localCategory) {
				continue
			}
			hint = ""
		}
		e.LocalHints[c.ID] = hint
		folder, name := compactLocal(c, homeMarket(s.Settings), hint)
		if e.Curated && folder == nationalFolder+"OTHER" {
			if e.ReviewOther {
				folder, name = reviewOtherStation(c, folder, name)
			} else {
				folder, name = refineOther(c, folder, name)
			}
		}
		// A previously verified home callsign with a matching market and
		// network outranks conflicting provider text for the same channel ID.
		if ok && old.Signature == editionSignature(c) && strings.HasPrefix(hint, "LOCALS | ") {
			parts := strings.Split(hint, " | ")
			if len(parts) == 3 && parts[1] != "NATIONALS" {
				net := parts[1]
				if old.Folder == "edition:"+homeFolder && strings.HasPrefix(old.Name, net+" · ") {
					for _, word := range strings.Fields(old.Name) {
						if st := stations[word]; st.Name != "" && st.Name == homeMarket(s.Settings) && st.Network == net && strings.HasSuffix(old.Name, " "+word) {
							folder, name = homeFolder, old.Name
						}
					}
				} else if body, found := strings.CutPrefix(old.Name, net+" · "); found {
					stationText, market, matched := strings.Cut(body, " · ")
					fields := strings.Fields(stationText)
					if matched && len(fields) > 0 {
						call := fields[0]
						if st := stations[call]; st.Name != "" && st.Name == market && market == homeMarket(s.Settings) && st.Network == net && st.State == parts[2] {
							folder, name = homeFolder, net+" · "+strings.TrimSpace(strings.TrimSpace(strings.TrimPrefix(stationText, call))+" "+call)
						}
					}
				}
			}
		}
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n\x00") {
			continue
		}
		key := "edition:" + folder
		if e.Folders[key] == nil {
			d := sha256.Sum256([]byte(key))
			id := 1000000000 + int(d[0])<<16 + int(d[1])<<8 + int(d[2])
			for used[id] {
				id++
			}
			used[id] = true
			e.Folders[key] = &Category{Key: key, Name: folder, Number: id}
		}
		e.Labels[c.ID] = editionLabel{editionSignature(c), name, key}
		duplicates[key+"\x00"+name] = append(duplicates[key+"\x00"+name], c.ID)
	}
	for _, ids := range duplicates {
		if len(ids) < 2 {
			continue
		}
		slices.Sort(ids)
		for n, id := range ids {
			v := e.Labels[id]
			v.Name += fmt.Sprintf(" · Feed %d", n+1)
			e.Labels[id] = v
		}
	}
	referenced := map[string]bool{}
	for _, v := range e.Labels {
		referenced[v.Folder] = true
	}
	for k := range e.Folders {
		if !referenced[k] && strings.HasPrefix(k, "edition:LOCALS | ") {
			delete(e.Folders, k)
		}
	}
	return &e
}
