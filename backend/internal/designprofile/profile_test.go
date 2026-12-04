package designprofile

import "testing"

func TestNormalizeHex(t *testing.T) {
	for in, want := range map[string]string{
		"#ABC":                    "#aabbcc",
		"#1E6FD9":                 "#1e6fd9",
		" #1e6fd9 ":               "#1e6fd9",
		"rgb(30,111,217)":         "#1e6fd9",
		"rgb(30 111 217)":         "#1e6fd9",
		"rgba(30, 111, 217, 1)":   "#1e6fd9",
		"rgba(30, 111, 217, 0.5)": "",
		"rgb(300,0,0)":            "",
		"red":                     "",
		"#12":                     "",
		"#gggggg":                 "",
		"":                        "",
	} {
		if got := NormalizeHex(in); got != want {
			t.Errorf("NormalizeHex(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProfileFillKeepsSetFields(t *testing.T) {
	p := Profile{Colors: Colors{Primary: "#111111"}, BodyFont: Font{Family: "Inter"}, ButtonRadiusSet: true}
	p.Fill(Profile{
		Theme:  "Astra",
		Colors: Colors{Primary: "#222222", Accent: "#333333"}, BodyFont: Font{Family: "Lato"}, HeadingFont: Font{Family: "Lora"},
		FooterColumns: 3, ButtonRadiusPx: 8, ButtonRadiusSet: true,
	})
	if p.Colors.Primary != "#111111" || p.BodyFont.Family != "Inter" {
		t.Fatalf("Fill overwrote a set field: %+v", p)
	}
	if p.Colors.Accent != "#333333" || p.HeadingFont.Family != "Lora" || p.FooterColumns != 3 || p.Theme != "Astra" {
		t.Fatalf("Fill left a gap: %+v", p)
	}
	if p.ButtonRadiusPx != 0 {
		t.Fatalf("a detected radius was replaced: %+v", p)
	}
	q := Profile{}
	q.Fill(Profile{ButtonRadiusSet: true})
	if !q.ButtonRadiusSet || q.ButtonRadiusPx != 0 {
		t.Fatalf("a detected 0px radius was lost: %+v", q)
	}
}

func TestProfileEmpty(t *testing.T) {
	if !(Profile{}).Empty() {
		t.Fatal("zero profile must be empty")
	}
	if (Profile{Header: "centered"}).Empty() {
		t.Fatal("profile with a header is not empty")
	}
}
