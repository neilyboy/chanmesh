package main

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var decoration = strings.NewReplacer("ᴴᴰ", " HD ", "ᶠᴴᴰ", " FHD ", "ᵁᴴᴰ", " UHD ", "ᴿᴬᵂ", " RAW ", "ᴴᴱⱽᶜ", " HEVC ", "ᴳᴮ", " GB ")
var nameTransport = regexp.MustCompile(`(?i)\b(?:aac|h[ ._-]?26[45]|avc|hevc|mpeg[ ._-]?ts|backup|back[ -]up|direct|raw feed|(?:1080|720|2160)[pi]?(?:[ -]?(?:25|30|50|60)fps)?|(?:25|30|50|60)fps)\b`)
var leadDecoration = regexp.MustCompile(`^[\s\p{P}\p{S}]+`)
var nameRegion = regexp.MustCompile(`(?i)^(?:live\s*[|:]\s*)?(?:us|usa|uk|gb|gbr|can|ca|au|aus|nz|ie|en|eng|english|united states|united kingdom|canada|australia|new zealand|ireland)(?:\s*[:|/•\])—–-]+\s*|\s+)`)
var endRegion = regexp.MustCompile(`(?i)\s*\((?:us|usa|uk|gb|canada|can|ca|au|aus|nz|ie|en|eng)\)\s*$`)
var episodeTitle = regexp.MustCompile(`(?i)(?:\s*[[(](?:new|repeat|premiere|hd|live)[\])]\s*)+$`)
var eventGroup = regexp.MustCompile(`(?i)(?:\b(?:ppv|events?|replays?|pay[ -]+per[ -]+view|nfhs|flosports|fite|triller|dazn|ifollow|league pass|match extra|nba team pass)\b|(?:espn|kayo|flo sports)[ +])`)
var emptyEvent = regexp.MustCompile(`(?i)\b(?:no (?:live |scheduled )?event(?:s)?(?: scheduled)?|off[ -]air|not in use|no game scheduled|placeholder|no stream available)\b`)
var numberedEvent = regexp.MustCompile(`\b\d{1,5}\s*$`)
var datedEvent = regexp.MustCompile(`(?i)\b(20\d{2}-\d{2}-\d{2})[T ](\d{1,2}):(\d{2})(?::\d{2})?`)
var matchup = regexp.MustCompile(`(?i)\s+(?:vs\.?|versus|v\.|@)\s+`)
var eventPrefix = regexp.MustCompile(`(?i)^(?:(?:[\p{L}\p{N} .+&'’\-]{2,45})\s*[:|]\s*|(?:[^-]{2,30}\b(?:live|\d{1,2}:\d{2}))\s*-\s*)`)
var regionalStation = regexp.MustCompile(`^([A-Z]{2})\s*\|\s*[^|]+\|`)

func fold(text string) string {
	return strings.Map(func(ch rune) rune {
		if unicode.Is(unicode.Mn, ch) {
			return -1
		}
		return ch
	}, norm.NFKD.String(decoration.Replace(text)))
}

func normalizedName(text string) string {
	text = fold(text)
	text = leadDecoration.ReplaceAllString(text, "")
	for next := nameRegion.ReplaceAllString(text, ""); next != text; next = nameRegion.ReplaceAllString(text, "") {
		text = next
	}
	text = endRegion.ReplaceAllString(text, "")
	text = nameTransport.ReplaceAllString(quality.ReplaceAllString(text, " "), " ")
	return normal(text)
}

func normalProgramme(text string) string {
	return normal(fold(episodeTitle.ReplaceAllString(text, "")))
}

func normalizedTVG(tvg string) string {
	tvg = strings.ToLower(strings.TrimSpace(tvg))
	switch tvg {
	case "", "0", "none", "null", "undefined", "n/a", "-", "noepg", "dummy":
		return ""
	}
	slug := strings.Join(words.FindAllString(fold(tvg), -1), "")
	if len(slug) < 4 {
		return ""
	}
	return slug
}

func isEvent(s Source) bool { return eventGroup.MatchString(s.Group) || event.MatchString(s.Name) }

// Numbered slots are provider allocations, not cross-provider programme identities.
func scheduledEventKey(source Source) string {
	stamp := datedEvent.FindStringSubmatchIndex(source.Name)
	if len(stamp) == 0 {
		return ""
	}
	title := strings.TrimSpace(source.Name[:stamp[0]])
	title = strings.TrimRight(title, " ([-")
	if last := strings.LastIndex(title, " ("); last >= 0 && strings.HasSuffix(title, ")") && matchup.MatchString(title[last:]) {
		title = strings.Trim(title[last:], " ()")
	}
	for i := 0; i < 3; i++ {
		next := eventPrefix.ReplaceAllString(title, "")
		if next == title {
			break
		}
		title = next
	}
	sides := matchup.Split(title, 2)
	if len(sides) != 2 {
		return ""
	}
	a, b := normalizedName(sides[0]), normalizedName(sides[1])
	if len(a) < 3 || len(b) < 3 || a == b {
		return ""
	}
	hour := source.Name[stamp[4]:stamp[5]]
	if len(hour) == 1 {
		hour = "0" + hour
	}
	return "event:" + source.Name[stamp[2]:stamp[3]] + "T" + hour + source.Name[stamp[6]:stamp[7]] + ":" + a + ":" + b
}

func qualifiedLocal(s Source) string {
	parts := strings.Split(s.Name, "|")
	if len(parts) < 3 {
		return ""
	}
	state := strings.ToLower(strings.TrimSpace(parts[0]))
	market := normal(parts[1])
	net := strings.ToLower(localNetwork.FindString(parts[len(parts)-1]))
	if states[state] == "" || market == "" || net == "" {
		return ""
	}
	return state + ":" + market + ":" + net
}
