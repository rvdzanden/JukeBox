package main

import "testing"

func TestNamenHulpjes(t *testing.T) {
	if normWord("P!nk") != "pnk" || normWord("Beggin'") != "beggin" || normWord("Måneskin") != "måneskin" {
		t.Fatal("normWord", normWord("P!nk"), normWord("Måneskin"))
	}
	if !reDisamb.MatchString("{{dp}}\n'''So What''' kan verwijzen naar") || reDisamb.MatchString("{{Infobox single") {
		t.Fatal("dp")
	}
	if ok, _ := factNumbersOK("stond 3 weken op 1 in 1973", "lijst ... 1973 ... 3 weken ... nummer 1"); !ok {
		t.Fatal("ok verwacht")
	}
	if ok, n := factNumbersOK("stond 5 weken op 1", "3 weken op nummer 1"); ok || n != "5" {
		t.Fatal("5 had moeten falen")
	}
	if ok, _ := factNumbersOK("plek 4", "plek 14"); ok {
		t.Fatal("4 zit niet los in 14")
	}
}
