package main

import "testing"

func TestUntimedDoubleheaderKeepsDifferentKickoffs(t *testing.T) {
	_, first := untimedMatchup("NFHS 4: Hawks vs Owls @ 6:00 PM ET")
	_, second := untimedMatchup("NFHS 5: Owls versus Hawks @ 8:00 PM ET")
	_, duplicate := untimedMatchup("NFHS 6: Owls versus Hawks @ 06:00 PM ET")
	if first == "" || first == second || first != duplicate {
		t.Fatalf("doubleheader must keep separate kickoff keys: %q, %q, %q", first, second, duplicate)
	}
}
