package main

import (
	"regexp"
	"strings"
)

const audioEvidence = "Audio service + station name + channel number"

var stationNumber = regexp.MustCompile(`^(?:(?:ch|channel) )?0*([1-9][0-9]{0,3}) (.+)$`)
var genericAudio = regexp.MustCompile(`^(?:channel|music|radio|station|feed|stream|live|test|offline|tba|tbd|unknown|coming soon|placeholder|audio|preview|no information)(?: [0-9]+)?$`)
var audioLetters = regexp.MustCompile(`[a-z]{3}`)

// Only strip leading service labels. Digits inside the actual title (e.g.
// Hits 1) and variants such as clean, explicit and live stay significant.
func audioStationKey(s Source) string {
	group := normal(fold(s.Group))
	n := normal(studioPlus.ReplaceAllString(fold(s.Name), "$1 plus "))
	brand := radioService(group)
	if brand == "" {
		brand = radioService(n)
	}
	if brand != "SiriusXM" && brand != "Music Choice" && brand != "Stingray" {
		return ""
	}
	if market := marketHint(s); market != "" && market != "us" && market != "usa" {
		return ""
	}
	if shift.MatchString(s.Name) || studioShiftID.MatchString(s.TVG) {
		return ""
	}
	n = strings.TrimPrefix(strings.TrimPrefix(n, "usa "), "us ")
	strip := func(title string) string {
		if m := radioServices.FindStringIndex(title); m != nil && m[0] == 0 && radioService(title) == brand {
			return strings.TrimSpace(title[m[1]:])
		}
		return title
	}
	n = strip(n)
	m := stationNumber.FindStringSubmatch(n)
	if m == nil {
		if audioLetters.MatchString(n) && !genericAudio.MatchString(n) && !radioServices.MatchString(n) {
			return "radio-name|" + brand + "|" + n
		}
		return ""
	}
	title := strip(m[2])
	if !audioLetters.MatchString(title) || genericAudio.MatchString(title) || radioServices.MatchString(title) {
		return ""
	}
	return "radio-number|" + brand + "|" + m[1] + "|" + title
}
