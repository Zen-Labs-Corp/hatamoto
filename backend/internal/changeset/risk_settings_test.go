package changeset

import "testing"

func TestClassifySettingsIsHigh(t *testing.T) {
	t.Parallel()
	for _, k := range []Kind{KindSiteSettings, KindThemeSettings} {
		it := Item{Kind: k, Op: OpUpsert, TargetID: "site:tagline", Payload: []byte(`{"value":"x"}`)}
		if got := Classify(it, nil, Env{}); got != (Verdict{Risk: RiskHigh, Reason: ReasonSettings}) {
			t.Errorf("%s: verdict = %+v, want high settings", k, got)
		}
	}
}

func TestDisplayChangeSettings(t *testing.T) {
	t.Parallel()
	o, n := displayChange(Item{Payload: []byte(`{"value":"#fff"}`)}, ReasonSettings, nil, "site:primary_color")
	if o != "" || n != "#fff" {
		t.Errorf("display = %q, %q", o, n)
	}
}
