package entity

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

// A colour picked with a custom picker is an inline style. Rich text keeps the
// colour and nothing else of the style attribute.
func TestSanitizeRichTextKeepsPickedColours(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"group with text and background colour",
			`<div class="wp-block-group has-text-color has-background" style="color:#fdf6e3;background-color:#2f4a3a;padding-top:32px;padding-right:32px"><p>Winter box</p></div>`,
			`<div class="wp-block-group has-text-color has-background" style="color: #fdf6e3; background-color: #2f4a3a"><p>Winter box</p></div>`},
		{"background only", `<div class="has-background" style="background-color:#F4EAD8">x</div>`, `<div class="has-background" style="background-color: #F4EAD8">x</div>`},
		{"short hex with alpha", `<p style="color:#fffa">x</p>`, `<p style="color: #fffa">x</p>`},
		{"rgba from the picker's alpha slider", `<div style="background-color:rgba(47,74,58,0.15)">x</div>`, `<div style="background-color: rgba(47,74,58,0.15)">x</div>`},
		{"space syntax", `<span style="color: rgb(47 74 58 / 50%)">x</span>`, `<span style="color: rgb(47 74 58 / 50%)">x</span>`},
		{"hsl", `<p style="background-color: hsl(150deg, 22%, 24%)">x</p>`, `<p style="background-color: hsl(150deg, 22%, 24%)">x</p>`},
		{"classic editor text colour", `<p><span style="color: #ff6600;">Order by Wednesday</span></p>`, `<p><span style="color: #ff6600">Order by Wednesday</span></p>`},
		{"important is dropped, the colour kept", `<p style="color:#123456 !important">x</p>`, `<p style="color: #123456">x</p>`},
		{"markup after a colour is dropped", `<div style="color:#123456;}</style><script>alert(1)</script>">x</div>`, `<div style="color: #123456">x</div>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := SanitizeRichText(c.in)
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			if again := SanitizeRichText(got); again != got {
				t.Errorf("not stable: %s", again)
			}
		})
	}
}

// Anything but a literal colour in color or background-color is dropped, and
// a style attribute left empty goes.
func TestSanitizeRichTextDropsOtherStyles(t *testing.T) {
	for _, in := range []string{
		`<div style="position:fixed;top:0;left:0;width:100%;height:100%">x</div>`,
		`<div style="background:url(javascript:alert(1))">x</div>`,
		`<div style="background-image:url(https://evil.test/a.png)">x</div>`,
		`<div style="background-color:url(https://evil.test/a.png)">x</div>`,
		`<div style="background-color:var(--wp--preset--color--accent)">x</div>`,
		`<div style="color:expression(alert(1))">x</div>`,
		`<div style="color:red">x</div>`,
		`<div style="color:#12345">x</div>`,
		`<div style="color:rgb(1,2)" onclick="alert(1)">x</div>`,
		`<div style="color:\75 rl(https://evil.test/a.png)">x</div>`,
		`<div style="background-color:linear-gradient(#fff,#000)">x</div>`,
		`<div style="font-size:40px;line-height:1">x</div>`,
	} {
		got := SanitizeRichText(in)
		if strings.Contains(got, "style=") {
			t.Errorf("%s\nkept a style: %s", in, got)
		}
		if strings.Contains(got, "<script") || strings.Contains(got, "onclick") {
			t.Errorf("%s\nkept markup: %s", in, got)
		}
	}
}

// The write path (an entity's content) keeps the colour too.
func TestSanitizeAttributesKeepsPickedColour(t *testing.T) {
	in := jsontext.Value(`{"content":"<div class=\"has-background\" style=\"background-color:#f4ead8;padding:24px\"><p>Opening hours</p></div>"}`)
	out, err := sanitizeAttributes(in)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(out); !strings.Contains(s, `background-color: #f4ead8`) || strings.Contains(s, "padding") {
		t.Errorf("content %s", s)
	}
}
