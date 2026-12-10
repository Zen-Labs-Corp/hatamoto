package media

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

const testXMPPacket = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:exif="http://ns.adobe.com/exif/1.0/"
    xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/"
    xmlns:ps="http://ns.adobe.com/photoshop/1.0/"
    xmlns:Iptc4xmpCore="http://iptc.org/std/Iptc4xmpCore/1.0/xmlns/"
    xmlns:Iptc4xmpExt="http://iptc.org/std/Iptc4xmpExt/2008-02-29/"
    xmlns:dc="http://purl.org/dc/elements/1.1/"
    xmlns:tiff="http://ns.adobe.com/tiff/1.0/"
    xmlns:drone-dji="http://www.dji.com/drone-dji/1.0/"
    exif:GPSLatitude="52,31.2N"
    drone-dji:GpsLongitude='+4.885'
    ps:Country="Netherlands"
    tiff:Make="TestCamera">
   <exif:GPSLongitude>4,53.1E</exif:GPSLongitude>
   <photoshop:City>Amsterdam</photoshop:City>
   <Iptc4xmpCore:Location>Dam Square</Iptc4xmpCore:Location>
   <Iptc4xmpExt:LocationShown><rdf:Bag><rdf:li>Royal Palace</rdf:li></rdf:Bag></Iptc4xmpExt:LocationShown>
   <photoshop:State/>
   <dc:rights><rdf:Alt><rdf:li xml:lang="x-default">(c) Some Author</rdf:li></rdf:Alt></dc:rights>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`

func TestBlankXMPLocation(t *testing.T) {
	in := []byte(testXMPPacket)
	out := append([]byte(nil), in...)
	if !blankXMPLocation(out) {
		t.Fatal("expected change")
	}
	if len(out) != len(in) {
		t.Fatal("length changed")
	}
	for _, gone := range []string{"52,31.2N", "+4.885", "Netherlands", "4,53.1E", "Amsterdam", "Dam Square", "Royal Palace", "GPSLatitude", "photoshop:State"} {
		if bytes.Contains(out, []byte(gone)) {
			t.Errorf("%q still present", gone)
		}
	}
	for _, kept := range []string{"(c) Some Author", `tiff:Make="TestCamera"`, "dc:rights"} {
		if !bytes.Contains(out, []byte(kept)) {
			t.Errorf("%q lost", kept)
		}
	}
	dec := xml.NewDecoder(bytes.NewReader(out))
	for {
		if _, err := dec.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("result is not well-formed: %v", err)
		}
	}
	if blankXMPLocation(out) {
		t.Error("second pass reported a change")
	}
}

func TestBlankXMPLocationNone(t *testing.T) {
	in := []byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:creator>A</dc:creator></x:xmpmeta>`)
	out := append([]byte(nil), in...)
	if blankXMPLocation(out) || !bytes.Equal(in, out) {
		t.Fatal("clean packet was modified")
	}
}

// A packet of unterminated or unclosed location elements must not make the
// blanker rescan the tail for every element (quadratic CPU).
func TestBlankXMPLocationLinear(t *testing.T) {
	for name, unit := range map[string]string{
		"no closing tag":     "<a:GPS>",
		"unterminated tag":   `<a:GPS "`,
		"unterminated plain": "<a:GPS ",
	} {
		t.Run(name, func(t *testing.T) {
			xmp := []byte(strings.Repeat(unit, (4<<20)/len(unit)))
			done := make(chan bool)
			go func() { done <- blankXMPLocation(xmp) }()
			select {
			case changed := <-done:
				if !changed {
					t.Error("nothing blanked")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("blankXMPLocation is not linear")
			}
		})
	}
}

// Unique location names defeat any per-name cache: every element must still
// cost O(1) amortised, with unclosed or far-closed elements alike.
func TestBlankXMPLocationLinearUniqueNames(t *testing.T) {
	const n = 400000 // ~16 MiB of unique tags
	var unclosed, far strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&unclosed, "<a:GPS%06d>", i)
		fmt.Fprintf(&far, "<a:GPS%06d>", i)
	}
	for i := n - 1; i >= 0; i-- { // closes arrive in reverse, at the very end
		fmt.Fprintf(&far, "</a:GPS%06d>", i)
	}
	for name, in := range map[string]string{"unclosed": unclosed.String(), "far closed": far.String()} {
		t.Run(name, func(t *testing.T) {
			xmp := []byte(in)
			done := make(chan bool)
			go func() { done <- blankXMPLocation(xmp) }()
			select {
			case changed := <-done:
				if !changed || len(bytes.TrimSpace(xmp)) != 0 || len(xmp) != len(in) {
					t.Error("unexpected output")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("blankXMPLocation is not linear")
			}
		})
	}
}
