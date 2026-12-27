package main

import (
	"strings"
	"testing"
)

func TestOtherReview(t *testing.T) {
	other := nationalFolder + "OTHER"
	for _, x := range []struct{ label, group, dest, part string }{
		{"Plex: Hong Kong Fight Club", "USA | PlexTV", "STREAMING | PLEX", "Hong Kong"},
		{"Phoenix Hong Kong Channel", "USA | International Package", "International", "Hong Kong"},
		{"KONG", "USA Locals", other, "KONG"},
		{"Three+1", "New Zealand | Locals (Test)", "New Zealand", "Three+1"},
		{"TVO", "Canada | Locals", "Canada", "TVO"},
		{"Tubi: Local News", "USA | Tubi TV", "STREAMING | TUBI", "Local News"},
		{"US My 49 (WCIX) Champaign", "USA | MY Locals", other, "WCIX (My 49)"},
		{"FL | Sarasota | IND-WXPX", "USA | Local IND", other, "WXPX (Independent)"},
	} {
		f, n := reviewOtherStation(Channel{Name: x.label, Sources: []Source{{Name: x.label, Group: x.group}}}, other, x.label)
		if f != x.dest || !strings.Contains(n, x.part) {
			t.Errorf("%s => %s / %s", x.label, f, n)
		}
	}
	c := Channel{Name: "NBC - FL - DAYTONA BEACH (WESH)", Sources: []Source{{Name: "NBC WESH", Provider: "a"}, {Name: "NBC WESH Orlando", Provider: "b"}}}
	if f, _ := reviewOtherStation(c, other, c.Name); f != nationalFolder+"NBC" {
		t.Fatal(f)
	}
	c.Sources = append(c.Sources, Source{Name: "ESPN"})
	if f, n := reviewOtherStation(c, other, c.Name); f != other || !strings.HasPrefix(n, "Mixed sources") {
		t.Fatal(f, n)
	}
}
