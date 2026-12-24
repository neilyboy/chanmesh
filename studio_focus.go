package main

import (
	"log"
	"regexp"
	"slices"
	"strings"
)

var moreNetworks = map[string]string{
	"news nation": "News", "newsmax2": "News", "scripps news": "News", "local now": "News", "the weather channel": "News", "newsy": "News", "court tv": "News",
	"espnews": "Sports", "espn news": "Sports", "cbssn": "Sports", "mlb network": "Sports", "nesn": "Sports", "yes network": "Sports", "sny": "Sports", "tvg": "Sports", "nbc golf": "Sports", "motogp": "Sports",
	"cartoon network": "Kids", "nick junior": "Kids", "nicktoons": "Kids", "universal kids": "Kids", "disney": "Kids", "disneyjr": "Kids", "disney channel": "Kids", "disney xd": "Kids",
	"tmc": "Movies", "hbo2": "Movies", "hbo 2": "Movies", "hbo family": "Movies", "hbo signature": "Movies", "epix": "Movies", "movieplex": "Movies", "sony movies": "Movies",
	"natgeo": "Discovery", "id": "Discovery", "american heroes channel": "Discovery", "ahc": "Discovery", "smithsonian channel": "Discovery", "the weather network": "News", "discovery life": "Discovery",
	"we tv": "Lifestyle", "wetv": "Lifestyle", "e": "Entertainment", "e entertainment": "Entertainment", "oxygen true crime": "Lifestyle", "destination america": "Lifestyle", "diy": "Lifestyle", "food network": "Lifestyle",
	"comet": "Entertainment", "cozi tv": "Entertainment", "get tv": "Entertainment", "gettv": "Entertainment", "pop tv": "Entertainment", "tru tv": "Entertainment", "tv one": "Entertainment", "axs tv": "Entertainment", "bbc america": "Entertainment", "bbcamer": "Entertainment", "the cw network": "Entertainment", "paramount network": "Entertainment", "vice": "Entertainment",
	"mtv2": "Music", "mtv live": "Music", "great american country": "Music", "revolt": "Music", "fuse": "Music", "music choice": "Music",
}

func (i *studioIndex) logFocus() {
	for _, mask := range []int{0, 3, 63, 95, 159} {
		counts := map[string]int{}
		total, multi := 0, 0
		for _, r := range i.rows {
			cat, why := i.basePlacement(r)
			cat, _ = i.filtered(r, cat, why, mask)
			if slices.Contains(studioOff, cat) {
				continue
			}
			if !slices.Contains(studioShelves, cat) {
				cat = "Custom"
			}
			counts[cat]++
			total++
			if r.flags&64 == 0 {
				multi++
			}
		}
		log.Printf("Guide audit mask=%d total=%d multipleProviders=%d categories=%v", mask, total, multi, counts)
	}
}

// Bit positions are persisted. Append new filters; never reorder.
var focusLabels = []string{"Outside the US", "Non-English programming", "Event feeds & replays", "Radio & audio only", "Shopping & infomercials", "No schedule and only one provider", "Only one provider", "No current program"}
var feedNoise = regexp.MustCompile(`\b(highlights?|replays?|pay per view|game pass|league pass|season pass|red button|live only|live events?|overflow|on demand|tba|tbd|no signal|test feed|test channel|upcoming|sign off|placeholder|offline|not available|top [0-9]+ plays)\b`)
var sportsSlot = regexp.MustCompile(`\b(whl|ohl|ahl|ncaa|ncaam|ncaaw|espn plus|espn extra|espn player|espn ppv|espn deportes extra|mls|ufc|pga|wwe|epl|efl|fifa|uefa|fiba|atp|wta|nfl sunday ticket|nhl center ice|mlb extra innings|nba league pass|flo[a-z]+|peacock|paramount plus|amazon prime|prime video|dazn|bein sports extra|sportsnet plus|apple tv|bally live|nfhs|court|mat|field|game|stream|race|feed|match|event|ppv|channel) [0-9]{1,5}\b`)
var trailingSlot = regexp.MustCompile(`(?:^| )[0-9]{2,5}$`)
var audioOnly = regexp.MustCompile(`\b(radio|sirius ?xm|music choice|stingray music|iheartradio|audio only|fm radio|dash radio|accuradio|tunein|dmx music)\b`)
var shopping = regexp.MustCompile(`\b(qvc[0-9]?|hsn[0-9]?|home shopping|shop hq|shophq|infomercials?|paid programming|shopping|shop lc|jewelry tv|jtv)\b`)
var overseas = regexp.MustCompile(`\b(united kingdom|canada|canadian|australia|australian|ireland|new zealand|british tv|sky uk|international channels)\b`)
var foreignEdition = regexp.MustCompile(`\b(en espanol|deportes|noticias|peliculas|latino|telenovelas|espanol|francais|portugues|espanhol)\b`)
var overseasID = regexp.MustCompile(`(?i)[.](ca|uk|gb|au|nz|ie|mx|de|es|fr|it|in|br|pt|pl|nl|jp|kr)$`)
var slotPlus = regexp.MustCompile(`(?i)\b(espn|paramount|apple tv|sportsnet)\s*\+\s*[:# -]*[0-9]+`)

func sourceFlags(s Source, guide []Programme, cat string) int {
	n, g := normalizedName(s.Name), normal(fold(s.Group))
	flags := 0
	if cat != "Local TV" && cat != "Other markets" {
		reg := region(s)
		if reg != "" && reg != "us" || overseasID.MatchString(s.TVG) || overseas.MatchString(g) || overseas.MatchString(n) || nonEnglishCountry.MatchString(s.Group) {
			flags |= 1
		}
	}
	v := sourceLanguage(s, guide, false)
	if v.Decision == "drop" && (v.Explicit || cat != "Local TV") || foreignEdition.MatchString(n+" "+g) {
		flags |= 2
	}
	if feedNoise.MatchString(n) || sportsSlot.MatchString(n) || slotPlus.MatchString(s.Name) || cat == "Sports" && (feedNoise.MatchString(g) || trailingSlot.MatchString(n)) {
		flags |= 4
	}
	if audioOnly.MatchString(n + " " + g) {
		flags |= 8
	}
	if shopping.MatchString(n + " " + g) {
		flags |= 16
	}
	return flags
}

func (i *studioIndex) finishFocus() {
	for _, r := range i.rows {
		first := i.groups[r.Sources[0].Group].Provider
		multi := false
		for _, src := range r.Sources {
			if i.groups[src.Group].Provider != first {
				multi = true
				break
			}
		}
		if !multi {
			r.flags |= 64
		}
		if r.Now == "" {
			r.flags |= 128
		}
		if !multi && r.Now == "" {
			r.flags |= 32
		}
	}
}

func (i *studioIndex) filtered(r *studioChannel, cat, why string, mask int) (string, string) {
	if mask == 0 || slices.Contains(studioOff, cat) || i.draft.Routes[r.ID] != "" {
		return cat, why
	}
	if k := slices.Index(studioShelves, cat); k >= 0 && mask&(256<<k) != 0 {
		return "Filtered", "Category hidden · " + cat
	}
	flags := r.flags & mask
	if cat == "Local TV" {
		flags &^= 32 | 64 | 128
	}
	for k, label := range focusLabels {
		if flags&(1<<k) != 0 {
			return "Filtered", label + " · " + cat
		}
	}
	return cat, why
}

// Only normalize exact network aliases. Preserve East/West, regional,
// language and numeric variants. These keys still need guide corroboration.
var networkAliases = map[string]string{
	"fox news channel": "fox news", "fox business network": "fox business", "cable news network": "cnn",
	"espn 2": "espn2", "espn u": "espnu", "fox sports 1": "fs1", "fox sports 2": "fs2", "nfl network": "nfl network",
	"the weather channel": "weather channel", "the discovery channel": "discovery", "discovery channel": "discovery",
	"national geographic channel": "nat geo", "national geographic": "nat geo", "natgeo": "nat geo", "the history channel": "history", "history channel": "history",
	"cartoon network us": "cartoon network", "disney jr": "disney junior", "nick": "nickelodeon", "nick jr": "nick junior",
	"american movie classics": "amc", "turner classic movies": "tcm", "home box office": "hbo", "the movie channel": "tmc",
	"turner network television": "tnt", "a and e": "a e", "usa network": "usa network", "game show network": "gsn",
	"home and garden television": "hgtv", "food network us": "food network", "the learning channel": "tlc",
	"music television": "mtv", "video hits one": "vh1", "country music television": "cmt",
}

func canonicalNetwork(n string) string {
	if x := networkAliases[strings.TrimSpace(n)]; x != "" {
		return x
	}
	return n
}
