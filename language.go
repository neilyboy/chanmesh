package main

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

const catalogVersion = 10

var nonEnglishCountry = regexp.MustCompile(`(?i)\b(france|spain|portugal|japan|china|korea|philippines|chile|ecuador|venezuela|uruguay|bolivia|paraguay|costa rica|guatemala|honduras|nicaragua|el salvador|dominican republic|puerto rico|panama|switzerland|austria|belgium|iceland|lithuania|latvia|estonia|slovenia|macedonia|bosnia|montenegro|kosovo|moldova|belarus|azerbaijan|kazakhstan|uzbekistan|georgia|gambia|senegal|cameroon|angola|ghana|uganda|tanzania|sudan|syria|lebanon|egypt|saudi arabia|qatar|kuwait|bahrain|oman|united arab emirates|jordan|palestine|yemen|libya|sri lanka|singapore|hong kong|taiwan|myanmar|laos|mongolia|vietnam|finland|iceland|département|schweiz|españa|deutschland|italia|brasil|méxico|francophone)\b`)
var genericEnglishGroup = regexp.MustCompile(`(?i)\b(sports?|football|baseball|basketball|hockey|cricket|rugby|tennis|motorsports?|racing|boxing|wrestling|golf|soccer|premier league|champions league|college|nfl|ncaaf|ncaa|ncaab|nba|wnba|nhl|mlb|ufc|mls|wwe|epl|efl|ppv|replays?|highlights|nfl redzone|directv|locals?|news|movies|kids|documentaries|documentary|entertainment|christmas|halloween|thanksgiving|shopping|weather|comedy|action|lifestyle|reality|cartoons|animation|adult|wildlife|religious|faith|national|on demand|classics)\b`)
var leadingRegion = regexp.MustCompile(`(?i)^\s*[^\p{L}\p{N}]*(?:live\s*[:|/←>•—–-]+\s*)?[^\p{L}\p{N}]*([a-z]{2,3})(?:[\s\p{P}\p{S}]|$)`)
var trailingRegion = regexp.MustCompile(`(?i)\(([a-z]{2,3})\)\s*$`)
var countrySuffix = regexp.MustCompile(`(?i)[. _|:/\-]([a-z]{2,3})$`)
var englishMedia = regexp.MustCompile(`(?i)\b(24\s*/\s*7|live only|radio|sirius\s*xm|8k|hulu original|disney original|prime video|sky store|netflix movies|reality shows|sci-fi|flosports|ifollow|fiba|ahl|ohl|whl|qmjhl|spfl|uefa|fifa|pdc|kayo|snooker|darts|triller|sportsnet|victory\+|premiership|championship|fa cup|wst play|nfhs|ncaaw|ncaam|mcc|australian|british)\b`)
var nonEnglishMedia = regexp.MustCompile(`(?i)\b(cinemania|coupang play|vix\+|fanatiz|canal\+|movistar\+.*estrenos|telenovelas|português|espanhol|películas|peliculas|filmes|séries turques)\b`)
var internationalGroup = regexp.MustCompile(`(?i)\b(world|international|caribbean|4k\s*/\s*uhd|multi[ -]?language)\b`)
var knownCountries = map[string]string{}

func init() {
	for _, k := range strings.Fields("us usa uk gb gbr ca can au aus ie irl nz eng en") {
		knownCountries[k] = "keep"
	}
	for _, k := range strings.Fields("ar fr fra bg bgr ru rus tr tur pt por br bra de deu ger it ita pl pol ro rou gr grc el al alb es esp mx mex cn chn jp jpn kr kor vn vnm in ind pk pak nl nld ua ukr se swe no nor dk dnk fi fin ir irn il isr ba bih rs srb hr hrv cz cze hu hun sk svk af afg bd bgd lk lka id idn ma mar tn tun dz dza et eth ng nga ke ken za zaf sa sau pe per co col cl chl uy ury py pry ec ecu ve ven ph phl th tha eg egy sy syr iq irq lb lbn jo jor ps pse ae are kw kwt qa qat bh bhr om omn ye yem ly lby tw twn hk hkg sg sgp my mys mm mmr kh khm la lao lt ltu lv lva ee est by blr md mda am arm az aze kz kaz uz uzb ge geo be bel ch che at aut is isl mk mkd si svn hr hrv mt mlt") {
		knownCountries[k] = "drop"
	}
}

func nonLatin(text string) bool {
	for _, r := range text {
		if unicode.In(r, unicode.Arabic, unicode.Cyrillic, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana, unicode.Devanagari, unicode.Thai, unicode.Hebrew, unicode.Greek, unicode.Bengali, unicode.Tamil) {
			return true
		}
	}
	return false
}

func explicitLanguage(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	lang, _, _ = strings.Cut(strings.ReplaceAll(lang, "_", "-"), "-")
	switch lang {
	case "en", "eng", "english":
		return "keep"
	case "und", "mul", "mis", "zxx", "":
		return ""
	}
	for _, r := range lang {
		if r < 'a' || r > 'z' {
			return ""
		}
	}
	if len(lang) == 2 || len(lang) == 3 {
		return "drop"
	}
	if foreign.MatchString(lang) || nonEnglishCountry.MatchString(lang) {
		return "drop"
	}
	return ""
}

func labelLanguage(label string) string {
	if foreign.MatchString(label) || nonEnglishCountry.MatchString(label) || nonLatin(label) {
		return "drop"
	}
	if match := leadingRegion.FindStringSubmatch(label); len(match) > 1 {
		if v := knownCountries[strings.ToLower(match[1])]; v != "" {
			return v
		}
	}
	if match := trailingRegion.FindStringSubmatch(label); len(match) > 1 {
		if v := knownCountries[strings.ToLower(match[1])]; v != "" {
			return v
		}
	}
	if english.MatchString(label) || regionPrefix.MatchString(label) {
		return "keep"
	}
	return ""
}

type LanguageVote struct {
	Decision string
	Explicit bool
}

var spanishGuideTitle = regexp.MustCompile(`(?i)\b(?:f[uú]tbol picante|f[uú]tbol (?:en vivo|espa[nñ]ol)|noticias (?:de|del|en)|la liga en vivo|deportes en vivo|en espa[nñ]ol|resumen del partido|la hora de|el show de)\b`)

func spanishProgramme(p Programme) bool {
	lang, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(p.Language)), "_", "-"), "-")
	switch lang {
	case "es", "spa", "spanish", "español":
		return true
	}
	return explicitLanguage(lang) == "" && spanishGuideTitle.MatchString(p.Title)
}

func sourceLanguage(source Source, guide []Programme, includeSpanish bool) LanguageVote {
	call := station(source.Name)
	if spanish.MatchString(source.Name+" "+source.Group) || spanish.MatchString(affiliateNetworks[call]+" "+stations[call].Network) {
		if includeSpanish && (region(source) == "us" || station(source.Name) != "") {
			return LanguageVote{"keep", true}
		}
		return LanguageVote{"drop", true}
	}
	explicit := explicitLanguage(source.Language)
	if explicit == "drop" || explicit == "" && nonLatin(source.Name) {
		return LanguageVote{"drop", true}
	}
	en, other, es, total := 0, 0, 0, 0
	for _, p := range guide {
		if p.Title == "" || emptyEvent.MatchString(p.Title) {
			continue
		}
		total++
		if spanishProgramme(p) {
			es++
			continue
		}
		switch explicitLanguage(p.Language) {
		case "keep":
			en++
		case "drop":
			other++
		}
	}
	if es >= 2 && es*3 >= total*2 {
		return LanguageVote{"drop", true}
	}
	if es > 0 && (es*2 >= total || es >= 2 && es*3 >= total) {
		return LanguageVote{"review", true}
	}
	if explicit != "" {
		return LanguageVote{explicit, true}
	}
	if en >= 2*other+1 {
		return LanguageVote{"keep", true}
	}
	if other >= 2*en+1 {
		return LanguageVote{"drop", true}
	}
	if match := countrySuffix.FindStringSubmatch(strings.TrimSpace(source.TVG)); len(match) > 1 {
		if v := knownCountries[strings.ToLower(match[1])]; v != "" {
			return LanguageVote{v, false}
		}
	}
	if v := labelLanguage(source.Name); v != "" {
		return LanguageVote{v, false}
	}
	if st := station(source.Name); st != "" && stations[st].State != "" {
		return LanguageVote{"keep", false}
	}
	return LanguageVote{}
}

type GroupLanguage struct {
	ID, Label, Decision, Reason string
	Count, English, NonEnglish  int
}

func providerGroupID(provider, label string) string {
	hash := sha256.Sum256([]byte(provider + "\x00" + strings.ToLower(strings.TrimSpace(label))))
	return fmt.Sprintf("provider-group:%x", hash[:16])
}

func providerLanguage(p *Provider, rules map[string]string, includeSpanish bool) (map[string]*GroupLanguage, map[string]string) {
	groups := map[string]*GroupLanguage{}
	votes := make(map[string]LanguageVote, len(p.Streams))
	for _, source := range p.Streams {
		id := providerGroupID(p.ID, source.Group)
		g := groups[id]
		if g == nil {
			g = &GroupLanguage{ID: id, Label: source.Group}
			groups[id] = g
		}
		g.Count++
		vote := sourceLanguage(source, p.Guide[strings.ToLower(strings.TrimSpace(source.TVG))], includeSpanish)
		votes[source.ID] = vote
		switch vote.Decision {
		case "keep":
			g.English++
		case "drop":
			g.NonEnglish++
		}
	}
	for _, g := range groups {
		label := labelLanguage(g.Label)
		known := g.English + g.NonEnglish
		switch {
		case rules[g.ID] != "":
			g.Decision, g.Reason = rules[g.ID], "Saved provider group rule"
		case rules["group:"+normal(g.Label)] != "":
			g.Decision, g.Reason = rules["group:"+normal(g.Label)], "Saved group-name rule"
		case spanish.MatchString(g.Label) && includeSpanish && label == "keep":
			g.Decision, g.Reason = "keep", "Spanish-language US local group"
		case spanish.MatchString(g.Label):
			g.Decision, g.Reason = "drop", "Spanish-language provider group"
		case label == "drop" || nonEnglishMedia.MatchString(g.Label):
			g.Decision, g.Reason = "drop", "Non-English country, language or script in group label"
		case label == "keep":
			g.Decision, g.Reason = "keep", "English region or language in group label"
		case known > 0 && g.NonEnglish*4 >= known*3 && (g.NonEnglish >= 3 || known >= g.Count/2+1):
			g.Decision, g.Reason = "drop", "Most recognized channels signal a non-English language"
		case known > 0 && g.English*4 >= known*3 && (g.English >= 3 || known >= g.Count/2+1):
			g.Decision, g.Reason = "keep", "Most recognized channels signal English"
		case (genericEnglishGroup.MatchString(g.Label) || englishMedia.MatchString(g.Label)) &&
			!internationalGroup.MatchString(g.Label) && (g.NonEnglish <= g.English || g.NonEnglish*4 <= g.Count):
			g.Decision, g.Reason = "keep", "English-language genre or event label"
		case known > 0 && g.English > 0 && g.NonEnglish > 0:
			g.Decision, g.Reason = "review", "Conflicting channel language clues"
		default:
			g.Decision, g.Reason = "review", "No reliable group language signal"
		}
	}
	decisions := make(map[string]string, len(p.Streams))
	guideReviews := map[string]*GroupLanguage{}
	for _, source := range p.Streams {
		g := groups[providerGroupID(p.ID, source.Group)]
		vote := votes[source.ID]
		decision := g.Decision
		if rules[g.ID] == "" && rules["group:"+normal(g.Label)] == "" {
			if decision == "keep" && vote.Decision == "drop" && vote.Explicit {
				decision = "drop"
			}
			if decision == "drop" && includeSpanish && vote.Decision == "keep" && spanish.MatchString(source.Name+" "+source.Group) {
				decision = "keep"
			}
			if decision == "keep" && vote.Decision == "review" {
				id := "guide-spanish:" + g.ID
				decision = rules[id]
				if decision == "" {
					decision = "review"
					if guideReviews[id] == nil {
						guideReviews[id] = &GroupLanguage{ID: id, Label: g.Label + " · Spanish guide", Decision: "review", Reason: "Mixed or limited Spanish programme evidence"}
					}
				}
			}
		}
		for _, key := range []string{"source:" + source.ID, "name:" + normal(source.Name)} {
			if override := rules[key]; override != "" {
				decision = override
				break
			}
		}
		decisions[source.ID] = decision
		if g.Decision == "keep" && decision == "review" {
			if review := guideReviews["guide-spanish:"+g.ID]; review != nil {
				review.Count++
			}
		}
	}
	for id, g := range guideReviews {
		if g.Count != 0 {
			groups[id] = g
		}
	}
	return groups, decisions
}
