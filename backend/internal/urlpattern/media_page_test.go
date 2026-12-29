package urlpattern

import "testing"

func TestMediaPagePath(t *testing.T) {
	const id = "2e0b8f2a-0903-4817-a21f-ed8a69a1e6f3"
	for p, want := range map[string]bool{
		"/media": true, "/media/": true, "/media/press": true, "/media/press/": true, "/media/press/2024/": true, "/media/in-the-news": true,
		"/media/" + id: false, "/media/" + id + "/": false, "/media/" + id + "/photo": false, "/media/" + id + "/photo.jpg": false,
		"/media/photo.jpg": false, "/media/2024/05/photo.jpg": false, "/media/press.html": false, "/media/a.b/c": false,
		"/media/../x": false, "/media//press": false, "/media/press//": false, "/media/Press": false, "/media/a%2fb": false, "/media/a b": false,
		"/mediator": false, "/media-kit": false, "/": false, "": false, "/fr/media/press": false,
	} {
		if got := MediaPagePath(p); got != want {
			t.Errorf("MediaPagePath(%q) = %v, want %v", p, got, want)
		}
	}
}
