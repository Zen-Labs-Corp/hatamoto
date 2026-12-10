package platformimport

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ErrTooComplex is returned when an XML file nests too deeply or has too many elements.
var ErrTooComplex = errors.New("file is too deeply nested or has too many elements")

// safeDecoder is an xml.Decoder that fails on deep nesting, on too many
// elements and on a document type that declares entities. Every token of the
// file passes through Token.
type safeDecoder struct {
	*xml.Decoder
	depth, elems int
	lim          Limits
}

func newSafeDecoder(r io.Reader, lim Limits) *safeDecoder {
	d := xml.NewDecoder(r)
	d.Strict = true
	d.Entity = nil // no entity beyond the five predefined ones
	d.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(label) {
		case "utf-8", "utf8", "us-ascii", "ascii":
			return in, nil
		}
		return nil, fmt.Errorf("character set %q is not supported: save the file as UTF-8", label)
	}
	return &safeDecoder{Decoder: d, lim: lim}
}

func (d *safeDecoder) Token() (xml.Token, error) {
	tok, err := d.Decoder.Token()
	if err != nil {
		return tok, err
	}
	switch t := tok.(type) {
	case xml.StartElement:
		d.depth++
		d.elems++
		if d.depth > d.lim.XMLDepth {
			return nil, fmt.Errorf("%w: elements nest more than %d levels deep", ErrTooComplex, d.lim.XMLDepth)
		}
		if d.elems > d.lim.XMLElements {
			return nil, fmt.Errorf("%w: more than %d elements", ErrTooComplex, d.lim.XMLElements)
		}
	case xml.EndElement:
		d.depth--
	case xml.Directive:
		if strings.Contains(strings.ToUpper(string(t)), "ENTITY") {
			return nil, fmt.Errorf("%w: entity declarations are not allowed", ErrUnknownFormat)
		}
	}
	return tok, nil
}

// node is one element with its text and children.
type node struct {
	name     string
	space    string
	attrs    map[string]string
	text     strings.Builder
	children []*node
}

// readNode reads the element that start opened, through Token so nesting
// stays bounded.
func (d *safeDecoder) readNode(start xml.StartElement) (*node, error) {
	n := &node{name: start.Name.Local, space: start.Name.Space, attrs: map[string]string{}}
	for _, a := range start.Attr {
		n.attrs[a.Name.Local] = a.Value
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			c, err := d.readNode(t)
			if err != nil {
				return nil, err
			}
			n.children = append(n.children, c)
		case xml.CharData:
			n.text.Write(t)
		case xml.EndElement:
			return n, nil
		}
	}
}

func (n *node) child(name string) *node {
	for _, c := range n.children {
		if c.name == name && !itunesNS(c.space) {
			return c
		}
	}
	return nil
}

func (n *node) all(name string) []*node {
	var out []*node
	for _, c := range n.children {
		if c.name == name && !itunesNS(c.space) {
			out = append(out, c)
		}
	}
	return out
}

// str is the trimmed text of the named child ("" when absent).
func (n *node) str(name string) string {
	if c := n.child(name); c != nil {
		return strings.TrimSpace(c.text.String())
	}
	return ""
}

// itunes is the trimmed text of the first itunes-namespaced child called name.
func (n *node) itunes(name string) string {
	for _, c := range n.children {
		if c.name == name && itunesNS(c.space) {
			return strings.TrimSpace(c.text.String())
		}
	}
	return ""
}
