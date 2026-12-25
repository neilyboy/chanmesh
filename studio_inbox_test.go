package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInboxComparison(t *testing.T) {
	makeBase := func() *catalogBase {
		return &catalogBase{groups: map[string]*studioGroup{"a": {Name: "Sports", Provider: "p"}, "b": {Name: "Other", Provider: "p"}}, providers: map[string]string{"p": "Provider"}, private: map[string]bool{}, listings: map[listingKey][]listingStamp{}}
	}
	a, b := makeBase(), makeBase()
	s := listingStamp{group: "a", name: "Slot", event: true}
	k := listingKey{"p", "123"}
	a.listings[k] = []listingStamp{s}
	b.listings[k] = []listingStamp{{group: "a", name: "Kickoff", event: true}}
	k.id = "dup"
	a.listings[k] = []listingStamp{s, s}
	b.listings[k] = []listingStamp{s}
	k.id = "private"
	a.listings[k] = []listingStamp{{group: "b", name: "secret", restricted: true}}
	b.listings[k] = []listingStamp{s}
	changes := compareCatalog(a, b)
	if len(changes) != 3 || changes[0].Kind != "Moved" || changes[1].Kind != "Removed" || changes[2].Kind != "Event update" {
		t.Fatal(changes)
	}
	if len(compareCatalog(b, b)) != 0 {
		t.Fatal("unchanged feed generated alerts")
	}
	f := studioFeed{inbox: changes}
	for _, url := range []string{"/", "/?q=secret", "/?restricted=1&q=secret", "/?kind=Removed"} {
		w := httptest.NewRecorder()
		f.changes(w, httptest.NewRequest("GET", url, nil))
		if strings.Contains(w.Body.String(), "secret") != strings.Contains(url, "restricted=1") {
			t.Fatal(w.Body.String())
		}
		if strings.Contains(url, "kind=") && !strings.Contains(w.Body.String(), `"total":1`) {
			t.Fatal(w.Body.String())
		}
	}
}
