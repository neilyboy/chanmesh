package main

import "testing"

func TestSuiteLinksAcceptOnlyPlainWebAddresses(t *testing.T) {
	withLogin := "creds=http://" + "user:pass" + "@server.example/"
	got := suiteLinks(" Dashboard = http://server.example/ ,Renewals=https://server.example:8010/,bad=javascript:alert(1)," + withLogin + ",=http://server.example/,nourl,file=file:///etc/passwd")
	if len(got) != 2 || got[0] != (suiteLink{"Dashboard", "http://server.example/"}) || got[1].Name != "Renewals" {
		t.Fatalf("unexpected links: %+v", got)
	}
	if len(suiteLinks("")) != 0 {
		t.Fatal("no links expected when unset")
	}
}
