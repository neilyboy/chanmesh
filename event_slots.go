package main

import (
	"regexp"
	"strconv"
	"strings"
)

type eventService struct {
	family
	label, slot *regexp.Regexp
}

func newEventService(key, name, pattern string, order int) eventService {
	return eventService{
		family{key: "event-slots:" + key, name: name + " Events", order: order},
		regexp.MustCompile("(?i)\\b" + pattern),
		regexp.MustCompile("(?i)^" + pattern + slotNumberPattern),
	}
}

const slotNumberPattern = `[\s#:_-]*(?:(?:events?|slots?|feeds?|channels?|streams?)\b[\s#:_-]*)?(\d{1,5})\b(?:$|\s|[:|_-])`

var genericSlotNumber = regexp.MustCompile("(?i)^" + slotNumberPattern)
var eventServices = []eventService{
	newEventService("espn-plus", "ESPN+", `espn\s*(?:\+|plus\b)`, 67),
	newEventService("nfhs", "NFHS", `nfhs(?:\s+network)?\b`, 68),
	newEventService("peacock", "Peacock", `peacock\b`, 69),
	newEventService("paramount-plus", "Paramount+", `paramount\s*(?:\+|plus\b)`, 70),
	newEventService("ppv", "PPV", `(?:ppv|pay[ -]+per[ -]+view)\b`, 71),
}
var otherEventSlots = family{key: "event-slots:other", name: "Other Events", order: 72}

func serviceForSlot(source Source) *eventService {
	for i := range eventServices {
		service := &eventServices[i]
		if service.label.MatchString(source.Group) || service.label.MatchString(source.Name) {
			return service
		}
	}
	return nil
}

func eventSlotSource(source Source, service *eventService) bool {
	if emptyEvent.MatchString(source.Name) {
		return true
	}
	if service == nil {
		return false
	}
	name := regionPrefix.ReplaceAllString(source.Name, "")
	normalized := normal(name)
	return service.slot.MatchString(name) || service.family.key == "event-slots:nfhs" ||
		service.label.MatchString(source.Group) && (genericSlotNumber.MatchString(name) || normalized == "" || unknownTeam.MatchString(normalized))
}

func idleSlotInfo(source Source, service *eventService) (family, int, string) {
	name := strings.TrimSpace(regionPrefix.ReplaceAllString(source.Name, ""))
	group := otherEventSlots
	if service != nil {
		group = service.family
		if m := service.slot.FindStringSubmatch(name); m != nil {
			number, _ := strconv.Atoi(m[1])
			if group.key != "event-slots:ppv" {
				return group, number, "slot:" + group.key + ":" + strconv.Itoa(number)
			}
			return group, number, ""
		}
	}
	if m := genericSlotNumber.FindStringSubmatch(name); m != nil {
		number, _ := strconv.Atoi(m[1])
		return group, number, ""
	}
	if m := numberedEvent.FindString(name); m != "" && !matchup.MatchString(name) && !datedEvent.MatchString(name) {
		number, _ := strconv.Atoi(strings.TrimSpace(m))
		return group, number, ""
	}
	return group, -1, ""
}
