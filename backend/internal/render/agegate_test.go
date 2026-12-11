package render

import (
	"bytes"
	"strings"
	"testing"
)

func renderAgeGate(t *testing.T, e *Engine, v *PageView) string {
	t.Helper()
	var b bytes.Buffer
	if err := e.RenderAgeGate(&b, v); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestAgeGateDOB(t *testing.T) {
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.AgeGate = &AgeGateView{
		Method: AgeMethodDOB, Action: "/-/age-confirm", Next: "/a?b=1", MinAge: 18,
		Countries: []AgeCountry{{Code: "FR", Name: "France"}},
		LeaveURL:  "https://example.test/away",
	}
	out := renderAgeGate(t, e, v)
	for _, w := range []string{
		`action="/-/age-confirm"`, `data-hm-age-country`, `name="dob_year"`, `name="dob_day"`, `name="dob_month"`,
		`for="hm-age-year"`, `id="hm-age-year"`, `for="hm-age-country"`, `<legend>Date of birth</legend>`,
		`<option value="FR">France</option>`, `name="next" value="/a?b=1"`, `href="https://example.test/away"`,
		`aria-labelledby="hm-age-gate-title"`, "Confirm your age",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("DOB gate lacks %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, `role="alert"`) || strings.Contains(out, "<script") {
		t.Errorf("unexpected alert or script:\n%s", out)
	}
}

func TestAgeGateYesNo(t *testing.T) {
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.AgeGate = &AgeGateView{
		Method: AgeMethodYesNo, Action: "/-/age-confirm", Next: "/", MinAge: 18,
		Overrides: []AgeOverride{{Name: "Atlantis", Age: 21}},
	}
	out := renderAgeGate(t, e, v)
	if strings.Contains(out, "<select") || strings.Contains(out, `name="dob_year"`) {
		t.Errorf("yes/no gate has DOB controls:\n%s", out)
	}
	for _, w := range []string{`name="answer" value="yes"`, `name="answer" value="no"`, "You must be 18 or older to enter.", "Atlantis: 21 or older"} {
		if !strings.Contains(out, w) {
			t.Errorf("yes/no gate lacks %q:\n%s", w, out)
		}
	}
}

func TestAgeGateError(t *testing.T) {
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.AgeGate = &AgeGateView{Method: AgeMethodDOB, Action: "/-/age-confirm", Error: "Too <young>", HasError: true}
	out := renderAgeGate(t, e, v)
	if !strings.Contains(out, `<p role="alert">Too &lt;young&gt;</p>`) {
		t.Errorf("no escaped alert:\n%s", out)
	}
}

func TestAgeGateStringOverrides(t *testing.T) {
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.StringOverrides = map[string]string{"age_heading": "Confirmez votre âge", "age_day": "Jour", "age_min": "Il faut avoir {n} ans."}
	v.AgeGate = &AgeGateView{Method: AgeMethodDOB, Action: "/-/age-confirm"}
	out := renderAgeGate(t, e, v)
	for _, w := range []string{"Confirmez votre âge", ">Jour</label>"} {
		if !strings.Contains(out, w) {
			t.Errorf("override lacks %q:\n%s", w, out)
		}
	}
	v.AgeGate = &AgeGateView{Method: AgeMethodYesNo, Action: "/-/age-confirm", MinAge: 16}
	if out := renderAgeGate(t, e, v); !strings.Contains(out, "Il faut avoir 16 ans.") {
		t.Errorf("yes/no override missing:\n%s", out)
	}
}

func TestAgeGateErrorKind(t *testing.T) {
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.AgeGate = &AgeGateView{Method: AgeMethodDOB, Action: "/-/age-confirm", HasError: true, ErrorKind: "young", ErrMin: 21}
	if out := renderAgeGate(t, e, v); !strings.Contains(out, `<p role="alert">You must be at least 21 to visit this site.</p>`) {
		t.Errorf("no young alert:\n%s", out)
	}
	v.AgeGate.ErrorKind = "date"
	if out := renderAgeGate(t, e, v); !strings.Contains(out, `<p role="alert">Please enter a valid date of birth.</p>`) {
		t.Errorf("no date alert:\n%s", out)
	}
}

func TestAgeGateRequiresView(t *testing.T) {
	e := newTestEngine(t, Options{})
	if err := e.RenderAgeGate(&bytes.Buffer{}, minimalView()); err == nil {
		t.Fatal("want an error without AgeGate")
	}
}
