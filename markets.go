package main

import (
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type stationMarket struct{ Name, State, Network string }

type tvMarket struct {
	states  []string
	aliases map[string]bool
	towns   map[[2]string]bool
}

type marketAlias struct {
	market, text, state string
}

type tvMarketIndex struct {
	names     []string
	markets   map[string]tvMarket
	stations  map[string]stationMarket
	zips      [100000]uint8
	aliases   []marketAlias
	ambiguous map[string]bool
}

var nationalMarkets = loadMarkets(marketData)
var stations = nationalMarkets.stations

func marketText(s string) string { return normal(fold(s)) }

func loadMarkets(data string) tvMarketIndex {
	out := tvMarketIndex{markets: map[string]tvMarket{}, stations: map[string]stationMarket{}, ambiguous: map[string]bool{}}
	firstName := map[string]string{}
	addAlias := func(name, state, text string) {
		text = marketText(text)
		if text == "" {
			return
		}
		out.aliases = append(out.aliases, marketAlias{name, text, strings.ToLower(state)})
	}
	decode := func(raw string, cols ...any) {
		if err := json.Unmarshal([]byte(raw), &cols); err != nil {
			panic("invalid embedded TV market index")
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		kind, raw, _ := strings.Cut(line, "\t")
		switch kind {
		case "market":
			var name string
			var states []string
			var cities [][2]string
			decode(raw, &name, &states, &cities)
			m := tvMarket{states: states, aliases: map[string]bool{}, towns: map[[2]string]bool{}}
			addCity := func(state, city string) {
				key := marketText(city)
				if key == "" || m.aliases[key] {
					return
				}
				m.aliases[key] = true
				addAlias(name, state, city)
				if other := firstName[key]; other != "" && other != name {
					out.ambiguous[key] = true
				}
				firstName[key] = name
			}
			addCity("", name)
			addNameParts := func(label string) {
				for _, part := range strings.FieldsFunc(label, func(ch rune) bool { return strings.ContainsRune("–-&/()", ch) }) {
					if len(marketText(part)) >= 4 {
						addCity("", part)
					}
				}
			}
			addNameParts(name)
			for _, city := range cities {
				addCity(city[0], city[1])
				if city[0] == "" {
					addNameParts(city[1])
				}
			}
			out.names = append(out.names, name)
			out.markets[name] = m
		case "station":
			var call, state, network string
			var id int
			decode(raw, &call, &id, &state, &network)
			out.stations[call] = stationMarket{out.names[id-1], state, network}
		case "zip":
			var start, end, id int
			decode(raw, &start, &end, &id)
			for z := start; z <= end; z++ {
				out.zips[z] = uint8(id)
			}
		case "town":
			var id int
			var state, name string
			decode(raw, &id, &state, &name)
			market := out.names[id-1]
			addAlias(market, state, name)
			out.markets[market].towns[[2]string{state, marketText(name)}] = true
		}
	}
	// Callsigns used by providers can outlast their FCC records.
	for call, market := range map[string]stationMarket{
		"WHOI": {"Peoria–Bloomington", "IL", "ABC"}, "WBTS": {"Boston", "MA", "NBC"},
		"WANF": {"Atlanta", "GA", "CBS"}, "WXTV": {"New York", "NY", "UNIVISION"},
		"WEEK": {"Peoria–Bloomington", "IL", "NBC"}, "WTVP": {"Peoria–Bloomington", "IL", "PBS"},
		"WMBD": {"Peoria–Bloomington", "IL", "CBS"}, "WYZZ": {"Peoria–Bloomington", "IL", "FOX"},
		"WAND": {"Champaign–Springfield–Decatur", "IL", "NBC"}, "WCIA": {"Champaign–Springfield–Decatur", "IL", "CBS"},
		"WICS": {"Champaign–Springfield–Decatur", "IL", "ABC"}, "WRSP": {"Champaign–Springfield–Decatur", "IL", "FOX"},
		"WILL": {"Champaign–Springfield–Decatur", "IL", "PBS"},
		"WHBF": {"Quad Cities", "IL", "CBS"}, "WQAD": {"Quad Cities", "IL", "ABC"},
		"KWQC": {"Quad Cities", "IA", "NBC"}, "KLJB": {"Quad Cities", "IA", "FOX"},
		"WJLA": {"Washington", "DC", "ABC"}, "WRC": {"Washington", "DC", "NBC"},
		"WUSA": {"Washington", "DC", "CBS"}, "WTTG": {"Washington", "DC", "FOX"},
	} {
		out.stations[call] = market
	}
	return out
}

func availableMarkets() []string { return nationalMarkets.names }

func zipMarket(zip string) string {
	if len(zip) != 5 || !zipCode.MatchString(zip) {
		return ""
	}
	z, _ := strconv.Atoi(zip)
	if id := nationalMarkets.zips[z]; id != 0 {
		return nationalMarkets.names[id-1]
	}
	return ""
}

func sourceInMarket(s Source, call, market string) bool {
	if known := stations[call].Name; known != "" {
		return known == market
	}
	m, ok := nationalMarkets.markets[market]
	if !ok || affiliateNetwork(s, call) == "" {
		return false
	}
	parts := strings.Split(s.Name, "|")
	for _, part := range parts[:len(parts)-1] {
		state := strings.TrimSpace(strings.ToUpper(part))
		if states[strings.ToLower(state)] != "" {
			if !slices.Contains(m.states, state) {
				return false
			}
			for _, part := range parts {
				if city := marketText(part); m.aliases[city] || m.towns[[2]string{state, city}] {
					return true
				}
			}
			break
		}
	}
	if local := qualifiedLocal(s); local != "" {
		state, rest, _ := strings.Cut(local, ":")
		city, _, _ := strings.Cut(rest, ":")
		return slices.Contains(m.states, strings.ToUpper(state)) && m.aliases[city]
	}
	name := " " + marketText(s.Name) + " "
	for city := range m.aliases {
		if !nationalMarkets.ambiguous[city] && strings.Contains(name, " "+city+" ") {
			return true
		}
	}
	return false
}

func searchMarkets(raw string) []string {
	query := marketText(raw)
	if query == "" {
		return availableMarkets()
	}
	result := []string{}
	if len(query) > 64 {
		return result
	}
	score := map[string]int{}
	for _, alias := range nationalMarkets.aliases {
		q := query
		if alias.state != "" {
			q = strings.TrimSuffix(q, " "+alias.state)
		}
		rank := 0
		switch {
		case alias.text == q:
			rank = 4
		case strings.HasPrefix(alias.text, q):
			rank = 3
		case strings.Contains(" "+alias.text+" ", " "+q+" "):
			rank = 2
		case len(q) >= 4 && adjacentMarketText(alias.text, q):
			rank = 1
		}
		if rank > 0 {
			if q != query {
				rank += 4
			}
			if rank > score[alias.market] {
				score[alias.market] = rank
			}
		}
	}
	for name := range score {
		result = append(result, name)
	}
	sort.Slice(result, func(i, j int) bool {
		if score[result[i]] != score[result[j]] {
			return score[result[i]] > score[result[j]]
		}
		return result[i] < result[j]
	})
	return result
}

func adjacentMarketText(a, b string) bool {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) > 1 {
		return false
	}
	for a != "" && b != "" && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	if a == "" {
		return true
	}
	if len(a) != len(b) {
		return a[1:] == b
	}
	return a[1:] == b[1:] || len(a) > 1 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:]
}
