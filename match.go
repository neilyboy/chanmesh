package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var decoration = strings.NewReplacer("ᴴᴰ", " HD ", "ᶠᴴᴰ", " FHD ", "ᵁᴴᴰ", " UHD ", "ᴿᴬᵂ", " RAW ", "ᴴᴱⱽᶜ", " HEVC ", "ᴳᴮ", " GB ")
var nameTransport = regexp.MustCompile(`(?i)\b(?:aac|h[ ._-]?26[45]|avc|hevc|mpeg[ ._-]?ts|backup|back[ -]up|direct|raw feed|(?:1080|720|2160)[pi]?(?:[ -]?(?:25|30|50|60)fps)?|(?:25|30|50|60)fps)\b`)
var leadDecoration = regexp.MustCompile(`^[\s\p{P}\p{S}]+`)
var nameRegion = regexp.MustCompile(`(?i)^(?:live\s*[|:]\s*)?(?:us|usa|uk|gb|gbr|can|ca|au|aus|nz|ie|en|eng|english|united states|united kingdom|canada|australia|new zealand|ireland)(?:\s*[:|/•\])—–-]+\s*|\s+)`)
var endRegion = regexp.MustCompile(`(?i)\s*\((?:us|usa|uk|gb|canada|can|ca|au|aus|nz|ie|en|eng)\)\s*$`)
var episodeTitle = regexp.MustCompile(`(?i)(?:\s*[[(](?:new|repeat|premiere|hd|live)[\])]\s*)+$`)
var eventGroup = regexp.MustCompile(`(?i)\b(?:ppv|events?|replays?|pay[ -]+per[ -]+view)\b`)
var emptyEvent = regexp.MustCompile(`(?i)\b(?:no (?:live |scheduled )?events?(?: scheduled)?|events? (?:has |have )?ended|off[ -]air|not in use|no game scheduled|placeholder|no stream available)\b`)
var numberedEvent = regexp.MustCompile(`\b\d{1,5}\s*$`)

const eventClock = `(\d{1,2}):(\d{2})(?::\d{2})?\s*(AM|PM)?\s*(Z|[+-]\d{2}:?\d{2}|UTC|GMT|[ECMP][SD]?T|BST)?\b`
const eventMonth = `Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|Jun(?:e)?|Jul(?:y)?|Aug(?:ust)?|Sep(?:t(?:ember)?)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?`

var datedEvent = regexp.MustCompile(`(?i)\b(20\d{2}-\d{2}-\d{2})[T ]` + eventClock)
var dayMonthEvent = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)?\s+(` + eventMonth + `)(?:,?\s+(20\d{2}))?\s*(?:@|at|,|-)?\s+` + eventClock)
var monthDayEvent = regexp.MustCompile(`(?i)\b(` + eventMonth + `)\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(20\d{2}))?\s*(?:@|at|,|-)?\s+` + eventClock)
var slotTitle = regexp.MustCompile(`(?i)^(?:(?:ppv|(?:live )?event|slot|feed|channel|stream)\s*[-#:]?\s*)?\d{1,5}$`)
var slotPrefix = regexp.MustCompile(`(?i)^(?:ppv|pay[ -]+per[ -]+view|(?:live )?event|slot|feed|channel|stream)$`)
var matchup = regexp.MustCompile(`(?i)\s+(?:vs\.?|versus|v\.|@)\s+`)

const clockToken = `(?:\d{1,2}:\d{2}|\d{1,2}\s*(?:am|pm))\b`

var matchupClockSuffix = regexp.MustCompile(`(?i)\s+@\s+(?:(?:\d{1,4}[./-]\d{1,2}(?:[./-]\d{1,4})?|\d{1,2}\s+(?:` + eventMonth + `)|(?:` + eventMonth + `)\s+\d{1,2})\s+)?` + clockToken + `.*$`)
var teamClockSuffix = regexp.MustCompile(`(?i)[\s|‧(]+` + clockToken + `.*$`)
var timeAsTeam = regexp.MustCompile(`(?i)^[\s(\[]*` + clockToken)
var schoolEventPrefix = regexp.MustCompile(`(?i)^(?:nfhs|high[ -]+school)\b`)
var nfhsLabel = regexp.MustCompile(`(?i)\bnfhs\b`)
var schoolEventLabel = regexp.MustCompile(`(?i)\bhigh[ -]+school\b`)
var unknownTeam = regexp.MustCompile(`^(?:tba|tbd|unknown|to be announced|to be determined)$`)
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

var broadcastLabels = regexp.MustCompile(`(?i)\b(?:above the rim|sky[ -]?cam|all[ -]?22|en espa[nñ]ol|spanish|coach(?:es)? film|home (?:feed|broadcast)|away (?:feed|broadcast)|multiview|multicast|alt cast)\b`)

func broadcastVariant(label string) string {
	var out []string
	for _, m := range broadcastLabels.FindAllString(label, -1) {
		k := strings.ReplaceAll(normal(m), " ", "")
		switch k {
		case "enespañol", "enespanol":
			k = "spanish"
		case "homebroadcast":
			k = "homefeed"
		case "awaybroadcast":
			k = "awayfeed"
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return ""
	}
	slices.Sort(out)
	return "cast:" + strings.Join(out, ":")
}

func isEvent(s Source) bool {
	return eventGroup.MatchString(s.Group) || event.MatchString(s.Name) || matchup.MatchString(s.Name) ||
		datedEvent.MatchString(s.Name) || dayMonthEvent.MatchString(s.Name) || monthDayEvent.MatchString(s.Name)
}

func eventTitle(title string) string {
	title = strings.TrimRight(strings.TrimSpace(title), " ([-")
	if last := strings.LastIndex(title, " ("); last >= 0 && strings.HasSuffix(title, ")") && matchup.MatchString(title[last:]) {
		title = strings.Trim(title[last:], " ()")
	}
	for i := 0; i < 3; i++ {
		next := eventPrefix.ReplaceAllString(title, "")
		prefix := strings.TrimRight(strings.TrimSuffix(title, next), " :|")
		if next == title || !matchup.MatchString(next) && !slotTitle.MatchString(prefix) && !slotPrefix.MatchString(prefix) {
			break
		}
		title = next
	}
	title = streamName(title)
	if len(normalProgramme(title)) < 3 || emptyEvent.MatchString(title) || slotTitle.MatchString(title) {
		return ""
	}
	switch normalProgramme(title) {
	case "event", "events", "live", "live event", "live events", "ppv", "to be announced", "tba", "upcoming event", "programming":
		return ""
	default:
		return title
	}
}

func eventTitleKey(title string) string {
	if sides := matchup.Split(title, 2); len(sides) == 2 {
		a, b := normalizedName(sides[0]), normalizedName(sides[1])
		if a > b {
			a, b = b, a
		}
		return a + ":" + b
	}
	return normalizedName(title)
}

func eventKey(p Programme) string {
	return "event:" + p.Start.UTC().Format("2006-01-02T15:04") + ":" + eventTitleKey(p.Title)
}

const advertisedZone = `\s*(Z|[+-]\d{2}:?\d{2}|UTC|GMT|[ECMP][SD]?T|BST)?\b`

var advertisedClock = regexp.MustCompile(`(?i)\b(\d{1,2}):(\d{2})(?::\d{2})?\s*(AM|PM)?` + advertisedZone)
var advertisedHour = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(AM|PM)` + advertisedZone)

func matchupClock(name string) []string {
	parts := advertisedClock.FindStringSubmatch(name)
	var clock []string
	if parts != nil {
		clock = parts[1:]
	} else if hour := advertisedHour.FindStringSubmatch(name); hour != nil {
		clock = []string{hour[1], "00", hour[2], hour[3]}
	} else {
		return nil
	}
	switch strings.ToUpper(clock[3]) {
	case "UTC", "GMT", "Z", "+0000", "+00:00", "-0000", "-00:00":
		clock[3] = "UTC"
	}
	return clock
}

func matchupKickoff(name string) string {
	clock := matchupClock(name)
	if clock == nil {
		return ""
	}
	at, err := eventTime("2000-01-01", []string{clock[0], clock[1], clock[2], ""})
	if err != nil {
		return ""
	}
	return at.Format("15:04")
}

func kickoffLocation(clock []string, fallback *time.Location) *time.Location {
	if len(clock) == 0 || clock[3] == "" {
		return fallback
	}
	zone := strings.ToUpper(clock[3])
	switch zone {
	case "ET", "CT", "MT", "PT":
		loc, _ := time.LoadLocation(map[string]string{
			"ET": "America/New_York", "CT": "America/Chicago", "MT": "America/Denver", "PT": "America/Los_Angeles",
		}[zone])
		return loc
	default:
		at, err := eventTime("2000-01-01", clock)
		if err != nil {
			return nil
		}
		_, offset := at.Zone()
		return time.FixedZone(zone, offset)
	}
}

func matchesKickoff(clock []string, localClock string, start time.Time) bool {
	if localClock == "" {
		return true
	}
	loc := kickoffLocation(clock, start.Location())
	return loc != nil && start.In(loc).Format("15:04") == localClock
}

func untimedMatchupKey(title, clock string) string {
	key := "event:untimed:" + eventTitleKey(title)
	if clock != "" {
		key += ":" + clock
	}
	return key
}

func untimedMatchup(name string) (title, key string) {
	clock := matchupKickoff(name)
	name = regionPrefix.ReplaceAllString(name, "")
	if prefix, rest, ok := strings.Cut(name, " - "); ok && schoolEventPrefix.MatchString(prefix) &&
		!strings.Contains(prefix, "|") && !strings.Contains(prefix, ": ") && !matchup.MatchString(prefix) {
		name = rest
	}
	sides := matchup.Split(eventTitle(matchupClockSuffix.ReplaceAllString(name, "")), 2)
	if len(sides) != 2 {
		return "", ""
	}
	for i, side := range sides {
		side = strings.TrimSpace(teamClockSuffix.ReplaceAllString(side, ""))
		normalized := normalizedName(side)
		if normalized == "" || slotTitle.MatchString(normalized) || unknownTeam.MatchString(normalized) || timeAsTeam.MatchString(side) {
			return "", ""
		}
		sides[i] = side
	}
	title = strings.Join(sides, " vs ")
	return title, untimedMatchupKey(title, clock)
}

func eventTime(date string, clock []string) (time.Time, error) {
	offset := strings.ToUpper(clock[3])
	switch offset {
	case "EST":
		offset = "-0500"
	case "EDT":
		offset = "-0400"
	case "CST":
		offset = "-0600"
	case "CDT":
		offset = "-0500"
	case "MST":
		offset = "-0700"
	case "MDT":
		offset = "-0600"
	case "PST":
		offset = "-0800"
	case "PDT":
		offset = "-0700"
	case "BST":
		offset = "+0100"
	case "", "Z", "UTC", "GMT":
		offset = "+0000"
	}
	timestamp, layout := date+" "+clock[0]+":"+clock[1], "2006-01-02 15:04"
	if clock[2] != "" {
		timestamp, layout = timestamp+" "+strings.ToUpper(clock[2]), "2006-01-02 3:04 PM"
	}
	switch offset {
	case "ET", "CT", "MT", "PT":
		loc := kickoffLocation(clock, nil)
		wall, err := time.Parse(layout, timestamp)
		if err != nil || loc == nil {
			return time.Time{}, fmt.Errorf("invalid local kickoff")
		}
		t := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, loc)
		const key = "2006-01-02 15:04"
		if t.Format(key) != wall.Format(key) || t.Add(time.Hour).Format(key) == wall.Format(key) || t.Add(-time.Hour).Format(key) == wall.Format(key) {
			return time.Time{}, fmt.Errorf("ambiguous or skipped kickoff")
		}
		return t, nil
	}
	return time.Parse(layout+" -0700", timestamp+" "+strings.ReplaceAll(offset, ":", ""))
}

func namedEvent(name string, now time.Time) Programme {
	return parseNamedEvent(name, now, false)
}

var stableDates = func() []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, r := range []*regexp.Regexp{datedEvent, dayMonthEvent, monthDayEvent} {
		out = append(out, regexp.MustCompile(strings.ReplaceAll(r.String(), "[ECMP][SD]?T", "[ECMP][SD]T")))
	}
	return out
}()

func parseNamedEvent(name string, now time.Time, stable bool) Programme {
	patterns := []*regexp.Regexp{datedEvent, dayMonthEvent, monthDayEvent}
	if stable {
		patterns = stableDates
	}
	for i, pattern := range patterns {
		index := pattern.FindStringIndex(name)
		if index == nil {
			continue
		}
		stamp := pattern.FindStringSubmatch(name[index[0]:])
		title := eventTitle(name[:index[0]])
		if title == "" {
			title = eventTitle(strings.TrimLeft(name[index[1]:], " )]:|-"))
		}
		if title == "" {
			continue
		}
		if i == 0 {
			if start, err := eventTime(stamp[1], stamp[2:]); err == nil {
				return Programme{Title: title, Start: start, Stop: start.Add(3 * time.Hour)}
			}
			continue
		}
		day, month := stamp[1], stamp[2]
		if i == 2 {
			day, month = month, day
		}
		m, err := time.Parse("Jan", month[:3])
		if err != nil {
			continue
		}
		year, err := strconv.Atoi(stamp[3])
		if err != nil {
			year = now.Year()
		}
		if len(day) == 1 {
			day = "0" + day
		}
		parse := func(y int) (time.Time, error) {
			return eventTime(fmt.Sprintf("%04d-%02d-%s", y, m.Month(), day), stamp[4:])
		}
		start, err := parse(year)
		if err != nil {
			continue
		}
		if stamp[3] == "" && start.Sub(now) > 180*24*time.Hour {
			start, err = parse(year - 1)
		}
		if stamp[3] == "" && now.Sub(start) > 180*24*time.Hour {
			start, err = parse(year + 1)
		}
		if err == nil {
			return Programme{Title: title, Start: start, Stop: start.Add(3 * time.Hour)}
		}
	}
	return Programme{}
}

func sameFinishedOccurrence(p Programme, clock string, clockParts []string, now time.Time) bool {
	loc := kickoffLocation(clockParts, p.Start.Location())
	if loc == nil {
		return false
	}
	start, localNow := p.Start.In(loc), now.In(loc)
	if clock != "" && start.Format("15:04") != clock {
		return false
	}
	year, month, day := localNow.Date()
	midnight := time.Date(year, month, day, 0, 0, 0, 0, loc)
	if !start.Before(midnight) {
		return true
	}
	const overnightGrace = 2 * time.Hour
	return !start.Before(midnight.AddDate(0, 0, -1)) && p.Stop.After(midnight) &&
		localNow.Before(midnight.Add(overnightGrace)) && (clock == "" || localNow.Format("15:04") < clock)
}

func scheduledEvent(source Source, guide []Programme, now time.Time) (Programme, []Programme, bool, bool, bool) {
	return scheduledEventMode(source, guide, now, false)
}
func scheduledEventMode(source Source, guide []Programme, now time.Time, stable bool) (Programme, []Programme, bool, bool, bool) {
	named := parseNamedEvent(source.Name, now, stable)
	var untimedKey, clock string
	var clockParts []string
	if named.Start.IsZero() && len(guide) > 0 {
		if title, key := untimedMatchup(source.Name); key != "" {
			untimedKey = eventTitleKey(title)
			clock, clockParts = matchupKickoff(source.Name), matchupClock(source.Name)
		}
	}
	delayLimit := named.Stop
	var schedule []Programme
	var idleUntil time.Time
	var matching []Programme
	cutoff := false
	finishedMatchup := false
	for _, p := range guide {
		if !named.Start.IsZero() && p.Stop.After(p.Start) && emptyEvent.MatchString(p.Title) {
			if !p.Start.After(named.Start) && p.Stop.After(named.Start) {
				if p.Stop.After(idleUntil) {
					idleUntil = p.Stop
				}
			} else if p.Start.After(named.Start) && p.Start.Before(named.Stop) {
				named.Stop = p.Start
				cutoff = true
			}
			continue
		}
		p.Title = eventTitle(p.Title)
		if p.Title == "" || !p.Stop.After(p.Start) {
			continue
		}
		if !named.Start.IsZero() {
			if eventKey(p) == eventKey(named) {
				return p, nil, true, false, false
			}
			if p.Start.After(named.Start) && !p.Start.After(delayLimit) && eventTitleKey(p.Title) == eventTitleKey(named.Title) {
				matching = append(matching, p)
			}
		} else if p.Stop.After(now) {
			schedule = append(schedule, p)
		} else if untimedKey != "" && eventTitleKey(p.Title) == untimedKey && sameFinishedOccurrence(p, clock, clockParts, now) {
			finishedMatchup = true
		}
	}
	if !idleUntil.IsZero() {
		var delayed Programme
		for _, p := range matching {
			if !p.Start.Before(idleUntil) && (delayed.Start.IsZero() || p.Start.Before(delayed.Start)) {
				delayed = p
			}
		}
		if !delayed.Start.IsZero() {
			return delayed, nil, true, false, false
		}
		return Programme{}, schedule, false, true, false
	}
	return named, schedule, cutoff, cutoff, finishedMatchup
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
