package designprofile

import "testing"

func names(cs []Candidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Name
	}
	return out
}

func TestRecommendNeverReturnsTheStarterAndCapsAtMax(t *testing.T) {
	cands := []Candidate{{Name: "starter"}, {Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}, {Name: "e"}}
	got := Recommend(Profile{}, "starter", cands, 3)
	if len(got) != 3 {
		t.Fatalf("got %v, want 3", names(got))
	}
	for _, c := range got {
		if c.Name == "starter" {
			t.Fatal("the starter was recommended")
		}
	}
	if got[0].Name != "a" || got[1].Name != "b" || got[2].Name != "c" {
		t.Fatalf("ties must break on name: %v", names(got))
	}
}

func TestRecommendSiteTypeOutranksFirstParty(t *testing.T) {
	cands := []Candidate{
		{Name: "official", FirstParty: true},
		{Name: "bloggy", SiteType: "blog"},
	}
	got := Recommend(Profile{SiteType: "blog"}, "x", cands, 3)
	if got[0].Name != "bloggy" {
		t.Fatalf("got %v", names(got))
	}
}

func TestRecommendDeduplicatesAndInstalledWins(t *testing.T) {
	cands := []Candidate{
		{Name: "sumi", Title: "Sumi", Screenshot: "https://example.test/s.png"},
		{Name: "sumi", Installed: true, Featured: true},
		{Name: "other"},
	}
	got := Recommend(Profile{}, "x", cands, 3)
	if len(got) != 2 || got[0].Name != "sumi" || !got[0].Installed || got[0].Screenshot == "" || got[0].Title != "Sumi" {
		t.Fatalf("got %+v", got)
	}
}

func TestRecommendDarkAndContractScoring(t *testing.T) {
	cands := []Candidate{{Name: "light"}, {Name: "dark", Dark: true}, {Name: "ready", Contract: true, Dark: true}}
	got := Recommend(Profile{Dark: true}, "x", cands, 3)
	if names(got)[0] != "ready" || names(got)[2] != "light" {
		t.Fatalf("dark profile: %v", names(got))
	}
	got = Recommend(Profile{}, "x", cands, 3)
	if names(got)[0] != "light" || names(got)[1] != "ready" || names(got)[2] != "dark" {
		t.Fatalf("light profile: %v", names(got))
	}
	if got := Recommend(Profile{}, "x", nil, 3); len(got) != 0 {
		t.Fatalf("no candidates: %v", got)
	}
}
