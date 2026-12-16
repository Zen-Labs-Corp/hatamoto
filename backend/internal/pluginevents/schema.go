package pluginevents

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"hatamoto.dev/core/internal/jsonx"
)

// Compile compiles an event payload schema (JSON Schema 2020-12). The resource
// name is not a file, so error text carries no path from the host.
func Compile(schema []byte) (*jsonschema.Schema, error) {
	const url = "mem://event.json"
	c := jsonschema.NewCompiler()
	c.Draft = jsonschema.Draft2020
	if err := c.AddResource(url, bytes.NewReader(schema)); err != nil {
		return nil, fmt.Errorf("pluginevents: parse event schema: %w", err)
	}
	sch, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("pluginevents: compile event schema: %w", err)
	}
	return sch, nil
}

// Validate checks payload against sch and returns the first violation as
// "<json pointer>: <message>", or nil when the payload is valid.
func Validate(sch *jsonschema.Schema, payload []byte) error {
	var doc any
	if err := jsonx.Unmarshal(payload, &doc, jsonx.StoredLoose); err != nil {
		return errors.New("payload is not valid JSON: " + err.Error())
	}
	err := sch.Validate(doc)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	for len(ve.Causes) > 0 {
		ve = ve.Causes[0]
	}
	path := ve.InstanceLocation
	if path == "" {
		path = "/"
	}
	return fmt.Errorf("%s: %s", path, ve.Message)
}

// StripPersonal returns payload without the properties whose schema says
// "x-personal": true, following "properties" and "items" at any depth. A personal "items" empties
// the array and a personal root schema leaves {}. When the
// payload holds nothing personal, changed is false and public is nil. Numbers
// and other kept values are copied as written.
func StripPersonal(schema, payload []byte) (public []byte, changed bool, err error) {
	var sch map[string]jsontext.Value
	if err := jsonx.Unmarshal(schema, &sch, jsonx.StoredLoose); err != nil {
		return nil, false, fmt.Errorf("pluginevents: read event schema: %w", err)
	}
	if personal(sch) {
		return []byte("{}"), true, nil
	}
	out, ch, err := strip(sch, jsontext.Value(payload))
	if err != nil {
		return nil, false, fmt.Errorf("pluginevents: read event payload: %w", err)
	}
	if !ch {
		return nil, false, nil
	}
	return out, true, nil
}

func strip(sch map[string]jsontext.Value, val jsontext.Value) (jsontext.Value, bool, error) {
	switch val.Kind() {
	case '{':
		props := schemaMap[map[string]jsontext.Value](sch["properties"])
		if len(props) == 0 {
			return val, false, nil
		}
		var obj map[string]jsontext.Value
		if err := jsonx.Unmarshal(val, &obj, jsonx.StoredLoose); err != nil {
			return nil, false, err
		}
		changed := false
		for name, sub := range props {
			v, ok := obj[name]
			if !ok {
				continue
			}
			if personal(sub) {
				delete(obj, name)
				changed = true
				continue
			}
			nv, ch, err := strip(sub, v)
			if err != nil {
				return nil, false, err
			}
			if ch {
				obj[name] = nv
				changed = true
			}
		}
		if !changed {
			return val, false, nil
		}
		out, err := jsonx.MarshalPinned(obj)
		return out, true, err
	case '[':
		items := schemaMap[jsontext.Value](sch["items"])
		if len(items) == 0 {
			return val, false, nil
		}
		if personal(items) {
			return jsontext.Value("[]"), true, nil
		}
		var arr []jsontext.Value
		if err := jsonx.Unmarshal(val, &arr, jsonx.StoredLoose); err != nil {
			return nil, false, err
		}
		changed := false
		for i, el := range arr {
			nv, ch, err := strip(items, el)
			if err != nil {
				return nil, false, err
			}
			if ch {
				arr[i] = nv
				changed = true
			}
		}
		if !changed {
			return val, false, nil
		}
		out, err := jsonx.MarshalPinned(arr)
		return out, true, err
	}
	return val, false, nil
}

// schemaMap decodes a sub-schema, or its "properties" object, from raw JSON.
// A non-object (a boolean schema, junk) reads as empty.
func schemaMap[T any](raw jsontext.Value) map[string]T {
	if len(raw) == 0 || raw.Kind() != '{' {
		return nil
	}
	var m map[string]T
	if err := jsonx.Unmarshal(raw, &m, jsonx.StoredLoose); err != nil {
		return nil
	}
	return m
}

func personal(sub map[string]jsontext.Value) bool {
	return string(sub["x-personal"]) == "true"
}
