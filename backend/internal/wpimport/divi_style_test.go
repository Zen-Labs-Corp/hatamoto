package wpimport

import (
	"reflect"
	"testing"
)

func TestDiviStyleMapsAttrs(t *testing.T) {
	pal := diviPalette{"#2563eb": "primary"}
	media := func(u string) string {
		if u == "https://old.example.test/wp-content/uploads/hero.jpg" {
			return "/media/imported/hero.jpg"
		}
		return ""
	}
	tests := []struct {
		name  string
		attrs map[string]string
		want  map[string]map[string]string
		drop  int
	}{
		{"hex", map[string]string{"background_color": "#0f172a"}, map[string]map[string]string{"base": {"bg": "#0f172a"}}, 0},
		{"palette", map[string]string{"background_color": "#2563EB"}, map[string]map[string]string{"base": {"bg": "primary"}}, 0},
		{"rgba", map[string]string{"background_color": "rgba(15,23,42,0.5)"}, map[string]map[string]string{"base": {"bg": "#0f172a80"}}, 0},
		{"text colour", map[string]string{"text_color": "#fff"}, map[string]map[string]string{"base": {"color": "#ffffff"}}, 0},
		{"text colour switch", map[string]string{"text_color": "light"}, nil, 0},
		{"padding", map[string]string{"custom_padding": "24px|0|24px|0|true|true"},
			map[string]map[string]string{"base": {"pt": "space-6", "pr": "space-0", "pb": "space-6", "pl": "space-0"}}, 0},
		{"padding gaps and literal", map[string]string{"custom_padding": "64px||18px|"},
			map[string]map[string]string{"base": {"pt": "space-10", "pb": "18px"}}, 0},
		{"padding breakpoints", map[string]string{"custom_padding_tablet": "20px|||", "custom_padding_phone": "8px|||"},
			map[string]map[string]string{"md": {"pt": "space-5"}, "sm": {"pt": "space-2"}}, 0},
		{"align", map[string]string{"text_orientation": "center"}, map[string]map[string]string{"base": {"ta": "center"}}, 0},
		{"justified", map[string]string{"text_orientation": "justified"}, map[string]map[string]string{"base": {"ta": "justify"}}, 0},
		{"bad colour", map[string]string{"background_color": "red"}, nil, 1},
		{"bad align", map[string]string{"text_orientation": "diagonal"}, nil, 1},
		{"bad padding", map[string]string{"custom_padding": "1em2|||"}, nil, 1},
		{"media image", map[string]string{"background_image": "https://old.example.test/wp-content/uploads/hero.jpg"},
			map[string]map[string]string{"base": {"bgimg": "/media/imported/hero.jpg", "bgsize": "cover"}}, 0},
		{"external image", map[string]string{"background_image": "https://elsewhere.example.com/x.jpg"}, nil, 1},
		{"nothing", map[string]string{"admin_label": "x"}, nil, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, drop := diviStyle(tc.attrs, pal, media)
			if !reflect.DeepEqual(got, tc.want) || drop != tc.drop {
				t.Errorf("got %v dropped %d, want %v dropped %d", got, drop, tc.want, tc.drop)
			}
		})
	}
}

func TestDiviStyleSpaceSnap(t *testing.T) {
	for in, want := range map[string]string{
		"24px": "space-6", "25px": "space-6", "18px": "18px", "0": "space-0", "0px": "space-0", "1px": "space-0",
		"97px": "space-12", "120px": "120px", "5%": "5%", "2rem": "2rem", "12": "space-3",
	} {
		if got, ok := diviSpace(in); !ok || got != want {
			t.Errorf("diviSpace(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "-4px", "12345px"} {
		if got, ok := diviSpace(in); ok {
			t.Errorf("diviSpace(%q) = %q, want no", in, got)
		}
	}
}

func TestDiviStylePaletteAndNilSafety(t *testing.T) {
	if diviPaletteOf(nil) != nil {
		t.Error("nil design gives a palette")
	}
	d := &DesignResult{}
	d.Profile.Colors.Primary = "#ABC"
	d.Profile.Colors.Text = "rgb(17,34,51)"
	pal := diviPaletteOf(d)
	if pal["#aabbcc"] != "primary" || pal["#112233"] != "text" || len(pal) != 2 {
		t.Errorf("palette = %v", pal)
	}
	if got, ok := diviColor("#abc", pal); !ok || got != "primary" {
		t.Errorf("diviColor = %q %v", got, ok)
	}
	if got, _ := diviStyle(map[string]string{"background_image": "/x.jpg"}, nil, nil); got != nil {
		t.Errorf("got %v", got)
	}
}
