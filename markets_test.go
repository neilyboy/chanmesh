package main

import (
	"slices"
	"strings"
	"testing"
)

func TestNationalMarketZIPCoverage(t *testing.T) {
	if got := len(availableMarkets()); got != 210 {
		t.Fatalf("got %d TV markets, want 210", got)
	}
	for zip, want := range map[string]string{
		"61602": "Peoria–Bloomington", "61530": "Peoria–Bloomington", "60601": "Chicago",
		"90012": "Los Angeles", "02108": "Boston", "04101": "Portland-Auburn",
		"99501": "Anchorage", "96813": "Honolulu", "99999": "", "ABCDE": "",
	} {
		if got := zipMarket(zip); got != want {
			t.Errorf("ZIP %s: got %q, want %q", zip, got, want)
		}
	}
	if got := stations["KOIN"]; !strings.Contains(got.Name, "Portland") || got.Network != "CBS" {
		t.Errorf("expected Oregon's CBS affiliate outside the former starter table, got %+v", got)
	}
}

func TestStarterStationMarketsRemainLocal(t *testing.T) {
	for market, calls := range map[string]string{
		"Washington":                    "WJLA WRC WUSA WTTG",
		"Quad Cities":                   "WHBF WQAD KWQC KLJB",
		"Champaign–Springfield–Decatur": "WAND WCIA WICS WRSP WILL",
	} {
		for _, call := range strings.Fields(calls) {
			if got := taxonomy(Source{Name: call, Group: "US Locals"}, Settings{Market: market})[0].key; got != "locals" {
				t.Errorf("%s did not appear in %s Locals: %s", call, market, got)
			}
		}
	}
	for label, market := range map[string]string{"NBC Davenport": "Quad Cities", "CBS Champaign": "Champaign–Springfield–Decatur", "NBC Washington DC": "Washington"} {
		if !sourceInMarket(Source{Name: label}, "", market) {
			t.Errorf("%s did not match %s", label, market)
		}
	}
}

func TestMarketSearchMatchesTownsAndTypos(t *testing.T) {
	const peoria = "Peoria–Bloomington"
	for _, query := range []string{"metamora", "Metamora, IL", "metmaora il", "peoria", "peoira", "Bloomington"} {
		if got := searchMarkets(query); !slices.Contains(got, peoria) {
			t.Errorf("query %q did not return %s: %v", query, peoria, got)
		}
	}
	if got := searchMarkets("Metamora, IL"); len(got) == 0 || got[0] != peoria {
		t.Fatalf("state-qualified town did not prioritize its market: %v", got)
	}
}
