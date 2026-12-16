package sdk

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Plugin events (SDK 0.35). A plugin declares the events it emits and the
// events of other plugins it subscribes to; the host stores each emitted event
// in a durable queue and calls the subscriber's on_event_<plugin>_<event>
// export. Delivery is at least once and unordered.
const (
	// MaxEmits and MaxSubscribes cap the declared lists.
	MaxEmits      = 16
	MaxSubscribes = 16
	// MaxEventSchemaBytes caps one declared payload schema.
	MaxEventSchemaBytes = 8 << 10
	// MaxEventPayloadBytes caps one emitted payload.
	MaxEventPayloadBytes = 32 << 10
	// MaxEventKeyBytes caps the idempotency key of an emit.
	MaxEventKeyBytes = 120
	// MaxEventHops caps the chain of events caused by events.
	MaxEventHops = 4
)

// EventSegmentPattern is the event part of an event name.
const EventSegmentPattern = `^[a-z][a-z0-9_]{0,39}$`

var eventSegment = regexp.MustCompile(EventSegmentPattern)

// maxEventSchemaDepth bounds the nesting of a declared schema.
const maxEventSchemaDepth = 8

// EventDecl declares one emitted event: its name ("<plugin>.<event>") and the
// JSON schema its payload must match.
type EventDecl struct {
	Name   string         `json:"name"`
	Schema jsontext.Value `json:"schema"`
}

// ValidEventName splits "<plugin>.<event>". The plugin part must match
// NamePattern and the event part EventSegmentPattern.
func ValidEventName(name string) (plugin, event string, ok bool) {
	plugin, event, found := strings.Cut(name, ".")
	if !found || !NamePattern.MatchString(plugin) || !eventSegment.MatchString(event) {
		return "", "", false
	}
	return plugin, event, true
}

// EventExport is the wasm export that receives the event: "on_event_" plus the
// name with "." and "-" replaced by "_".
func EventExport(name string) string {
	return "on_event_" + strings.NewReplacer(".", "_", "-", "_").Replace(name)
}

// validateEvents checks Manifest.Emits and Manifest.Subscribes (SDK 0.35). It
// is inert when both are empty, so older manifests are unaffected.
func (m Manifest) validateEvents() error {
	personal := slices.Contains(m.Permissions, PermEventsPersonal)
	if len(m.Emits) == 0 && len(m.Subscribes) == 0 && !personal {
		return nil
	}
	if ok, _ := Satisfies("0.34.0", m.SDK); ok {
		return fmt.Errorf("sdk: plugin %q: emits, subscribes and events.personal need SDK 0.35: declare \"sdk\": \"^0.35\"", m.Name)
	}
	if personal && len(m.Subscribes) == 0 {
		return fmt.Errorf("sdk: plugin %q: events.personal needs a subscribes entry", m.Name)
	}
	if len(m.Emits) > MaxEmits {
		return fmt.Errorf("sdk: plugin %q: at most %d emits entries", m.Name, MaxEmits)
	}
	seen := map[string]bool{}
	for i, e := range m.Emits {
		plugin, _, ok := ValidEventName(e.Name)
		if !ok {
			return fmt.Errorf("sdk: plugin %q: emits[%d] name %q (want <plugin>.<event>, event %s)", m.Name, i, e.Name, EventSegmentPattern)
		}
		if plugin != m.Name {
			return fmt.Errorf("sdk: plugin %q: emits[%d] name %q must start with %q", m.Name, i, e.Name, m.Name+".")
		}
		if seen[e.Name] {
			return fmt.Errorf("sdk: plugin %q: emits lists %q twice", m.Name, e.Name)
		}
		seen[e.Name] = true
		if len(e.Schema) > MaxEventSchemaBytes {
			return fmt.Errorf("sdk: plugin %q: emits[%d] schema is over %d bytes", m.Name, i, MaxEventSchemaBytes)
		}
		if err := validateEventSchema(e.Schema); err != nil {
			return fmt.Errorf("sdk: plugin %q: emits[%d] schema: %w", m.Name, i, err)
		}
	}
	if len(m.Subscribes) > MaxSubscribes {
		return fmt.Errorf("sdk: plugin %q: at most %d subscribes entries", m.Name, MaxSubscribes)
	}
	seen = map[string]bool{}
	exports := map[string]string{}
	for i, s := range m.Subscribes {
		plugin, _, ok := ValidEventName(s)
		if !ok {
			return fmt.Errorf("sdk: plugin %q: subscribes[%d] %q (want <plugin>.<event>, event %s)", m.Name, i, s, EventSegmentPattern)
		}
		if plugin == m.Name {
			return fmt.Errorf("sdk: plugin %q: subscribes[%d] %q names the plugin itself", m.Name, i, s)
		}
		if seen[s] {
			return fmt.Errorf("sdk: plugin %q: subscribes lists %q twice", m.Name, s)
		}
		seen[s] = true
		export := EventExport(s)
		if other, dup := exports[export]; dup {
			return fmt.Errorf("sdk: plugin %q: subscribes %q and %q both map to the export %s", m.Name, other, s, export)
		}
		exports[export] = s
	}
	return nil
}

// validateEventSchema accepts the schema subset events use: a root object
// schema built from type, properties, required, items, enum, maxLength and the
// boolean x-personal.
func validateEventSchema(raw jsontext.Value) error {
	if len(raw) == 0 {
		return fmt.Errorf("is required")
	}
	var v any
	if err := jsonv2.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("is not valid JSON: %w", err)
	}
	root, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("must be a JSON object")
	}
	if root["type"] != "object" {
		return fmt.Errorf(`root "type" must be "object"`)
	}
	return walkEventSchema(root, "schema", 0)
}

var eventSchemaTypes = map[string]bool{"object": true, "string": true, "number": true, "integer": true, "boolean": true, "array": true, "null": true}

func walkEventSchema(s map[string]any, path string, depth int) error {
	if depth > maxEventSchemaDepth {
		return fmt.Errorf("%s is nested deeper than %d levels", path, maxEventSchemaDepth)
	}
	for k, val := range s {
		switch k {
		case "type":
			names, _ := val.([]any)
			if str, ok := val.(string); ok {
				names = []any{str}
			}
			if len(names) == 0 {
				return fmt.Errorf(`%s: "type" must be a type name or a list of them`, path)
			}
			for _, n := range names {
				if name, ok := n.(string); !ok || !eventSchemaTypes[name] {
					return fmt.Errorf("%s: unknown type %v", path, n)
				}
			}
		case "properties":
			props, ok := val.(map[string]any)
			if !ok {
				return fmt.Errorf(`%s: "properties" must be an object`, path)
			}
			for name, p := range props {
				sub, ok := p.(map[string]any)
				if !ok {
					return fmt.Errorf("%s.%s must be a schema object", path, name)
				}
				if err := walkEventSchema(sub, path+"."+name, depth+1); err != nil {
					return err
				}
			}
		case "required":
			list, ok := val.([]any)
			if !ok {
				return fmt.Errorf(`%s: "required" must be a list of names`, path)
			}
			for _, n := range list {
				if _, ok := n.(string); !ok {
					return fmt.Errorf(`%s: "required" must be a list of names`, path)
				}
			}
		case "items":
			sub, ok := val.(map[string]any)
			if !ok {
				return fmt.Errorf(`%s: "items" must be a schema object`, path)
			}
			if err := walkEventSchema(sub, path+"[]", depth+1); err != nil {
				return err
			}
		case "enum":
			if _, ok := val.([]any); !ok {
				return fmt.Errorf(`%s: "enum" must be a list`, path)
			}
		case "maxLength":
			n, ok := val.(float64)
			if !ok || n < 0 || n != float64(int64(n)) {
				return fmt.Errorf(`%s: "maxLength" must be a non-negative integer`, path)
			}
		case "x-personal":
			if _, ok := val.(bool); !ok {
				return fmt.Errorf(`%s: "x-personal" must be true or false`, path)
			}
		default:
			return fmt.Errorf("%s: keyword %q is not allowed (use type, properties, required, items, enum, maxLength, x-personal)", path, k)
		}
	}
	return nil
}
