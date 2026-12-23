package media

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func noFormats(context.Context) Formats { return Formats{} }

// fallbackWidths returns the widths of the original-format copies except the
// thumbnail, ascending.
func fallbackWidths(m *Media) []int {
	var out []int
	for _, v := range m.Variants {
		if v.Format == "" && v.Size != "thumbnail" {
			out = append(out, v.Width)
		}
	}
	slices.Sort(out)
	return out
}

func TestLargeSourceGetsXLargeAndXXLargeCopies(t *testing.T) {
	svc, _ := newModernService(t, noFormats)
	m, err := svc.Upload(context.Background(), nil, bytes.NewReader(jpegPhoto(t, 3000, 2000)), "hero.jpg", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := fallbackWidths(m); !slices.Equal(got, []int{300, 1024, 1600, 2400}) {
		t.Fatalf("widths = %v", got)
	}
	if th := variantBy(m, "thumbnail", ""); th == nil || th.Width != 150 {
		t.Errorf("thumbnail = %+v", th)
	}
	for size, h := range map[string]int{"xlarge": 1067, "xxlarge": 1600} {
		v := variantBy(m, size, "")
		if v == nil {
			t.Fatalf("no %s copy", size)
		}
		if v.Height < h-1 || v.Height > h+1 {
			t.Errorf("%s height = %d, want about %d", size, v.Height, h)
		}
		if !strings.HasSuffix(v.Path, "_"+size+".jpg") {
			t.Errorf("%s path = %s", size, v.Path)
		}
		if _, err := os.Stat(svc.local.localPath(v.Path)); err != nil {
			t.Errorf("%s file: %v", size, err)
		}
	}
}

func TestNoUpscaledCopies(t *testing.T) {
	for _, c := range []struct {
		w    int
		want []int
	}{
		{800, []int{300}}, {1024, []int{300}}, {1300, []int{300, 1024}},
		{1700, []int{300, 1024, 1600}}, {3000, []int{300, 1024, 1600, 2400}},
	} {
		svc, _ := newModernService(t, noFormats)
		m, err := svc.Upload(context.Background(), nil, bytes.NewReader(jpegPhoto(t, c.w, c.w*2/3)), "a.jpg", "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := fallbackWidths(m); !slices.Equal(got, c.want) {
			t.Errorf("source %d: widths = %v, want %v", c.w, got, c.want)
		}
	}
}

// WebP only: an AVIF encode at 2400 px is slow.
func TestXXLargeGetsWebPCopy(t *testing.T) {
	svc, _ := newModernService(t, func(context.Context) Formats { return Formats{WebP: true} })
	m, err := svc.Upload(context.Background(), nil, bytes.NewReader(jpegPhoto(t, 3000, 2000)), "hero.jpg", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	w, j := variantBy(m, "xxlarge", "image/webp"), variantBy(m, "xxlarge", "")
	if w == nil || j == nil {
		t.Fatalf("variants = %+v", m.Variants)
	}
	if w.Width != 2400 {
		t.Errorf("webp copy = %+v", w)
	}
	if wb, jb := fileHead(t, svc, w.Path), fileHead(t, svc, j.Path); len(wb) >= len(jb) {
		t.Errorf("webp %d bytes is not smaller than jpeg %d", len(wb), len(jb))
	}
}

func TestPrivateImageGetsNoXLargeCopies(t *testing.T) {
	svc, repo, _, _ := newPrivateService(t)
	bg := context.Background()
	if err := repo.SetFolderPrivate(bg, "/Secret", true, nil); err != nil {
		t.Fatal(err)
	}
	data := jpegPhoto(t, 2000, 1300)
	m, err := svc.UploadInFolder(bg, nil, bytes.NewReader(data), "a.jpg", "Secret", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if variantBy(m, "large", "") == nil {
		t.Fatalf("no large copy: %+v", m.Variants)
	}
	for _, v := range m.Variants {
		if v.Size == "xlarge" || v.Size == "xxlarge" {
			t.Errorf("private image has %s copy", v.Size)
		}
	}
}

func TestRegenerateAddsNewSizesToOldRows(t *testing.T) {
	svc, repo := newModernService(t, noFormats)
	bg := context.Background()
	m, err := svc.Upload(bg, nil, bytes.NewReader(jpegPhoto(t, 3000, 2000)), "hero.jpg", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	oldLarge := variantBy(m, "large", "").Path
	// Imitate a row stored before the two sizes existed.
	var old []ImageVariant
	for _, v := range repo.byID[m.ID].Variants {
		if v.Size == "xlarge" || v.Size == "xxlarge" {
			if err := svc.store.Delete(bg, v.Path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		old = append(old, v)
	}
	repo.byID[m.ID].Variants = old

	got, err := svc.RegenerateVariants(bg, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := fallbackWidths(got); !slices.Equal(w, []int{300, 1024, 1600, 2400}) {
		t.Fatalf("widths = %v", w)
	}
	for _, v := range got.Variants {
		if _, err := os.Stat(svc.local.localPath(v.Path)); err != nil {
			t.Errorf("%s file: %v", v.Size, err)
		}
	}
	if _, err := os.Stat(svc.local.localPath(oldLarge)); err != nil {
		t.Errorf("old large copy gone: %v", err)
	}
	if len(repo.byID[m.ID].Variants) != len(got.Variants) {
		t.Error("variants not persisted")
	}
}
