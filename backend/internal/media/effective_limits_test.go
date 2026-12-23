package media

import (
	"context"
	"testing"
)

var pdfHead = []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

func TestUploadDefaultLimitAcceptsMidSizePDF(t *testing.T) {
	svc := newTestService(t, DefaultConfig())
	ctx := context.Background()
	const ok, big = 25 << 20, 60 << 20
	if _, err := svc.Upload(ctx, nil, genBody(pdfHead, ok), "report.pdf", "", ok); err != nil {
		t.Fatalf("25 MiB pdf: %v", err)
	}
	_, err := svc.Upload(ctx, nil, genBody(pdfHead, big), "big.pdf", "", big)
	tooLarge(t, err, 50)
}

func TestLimitSourceAppliesToTheNextUpload(t *testing.T) {
	svc := newTestService(t, DefaultConfig())
	ctx := context.Background()
	ten := 10
	svc.SetLimitSource(func(context.Context) (Overrides, error) { return Overrides{DocMB: &ten}, nil })
	const size = 12 << 20
	_, err := svc.Upload(ctx, nil, genBody(pdfHead, size), "a.pdf", "", size)
	tooLarge(t, err, 10)
	if got := svc.Limits(ctx).MaxSizeMB; got != 10 {
		t.Errorf("Limits = %d, want 10", got)
	}
	if got := svc.Config().MaxSizeMB; got != 100 {
		t.Errorf("Config ceiling = %d, want 100", got)
	}

	svc.SetLimitSource(nil)
	if _, err := svc.Upload(ctx, nil, genBody(pdfHead, size), "a.pdf", "", size); err != nil {
		t.Fatalf("after the source is cleared: %v", err)
	}
}
