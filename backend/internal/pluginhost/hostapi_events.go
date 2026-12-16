package pluginhost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"hatamoto.dev/core/internal/pluginevents"
	"hatamoto.dev/sdk"
)

// events.emit needs no permission: the manifest's own `emits` list is the gate.
// Inside a run fnPhases denies it in both phases.
func init() { hostFns[sdk.FnEventsEmit] = hostFn{run: fnEventsEmit} }

// eventSchemas caches compiled event schemas by plugin, event and schema hash,
// so an updated manifest never meets a stale schema.
var eventSchemas sync.Map // string -> *jsonschema.Schema

func eventSchema(plugin string, d sdk.EventDecl) (*jsonschema.Schema, error) {
	sum := sha256.Sum256(d.Schema)
	key := fmt.Sprintf("%s\x00%s\x00%x", plugin, d.Name, sum)
	if s, ok := eventSchemas.Load(key); ok {
		return s.(*jsonschema.Schema), nil
	}
	s, err := pluginevents.Compile(d.Schema)
	if err != nil {
		return nil, err
	}
	eventSchemas.Store(key, s)
	return s, nil
}

// jsonbSafe refuses what PostgreSQL's jsonb cannot hold: a NUL character in a
// string or in a property name (written \u0000), and text that is not valid
// JSON or UTF-8, including an unpaired surrogate escape.
func jsonbSafe(payload []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(payload))
	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("not valid JSON text: %v", err)
		}
		if tok.Kind() == '"' && strings.ContainsRune(tok.String(), 0) {
			return errors.New("a string holds the character \\u0000")
		}
	}
}

func fnEventsEmit(ctx context.Context, a *API, e *callEnv, args jsontext.Value) (any, error) {
	if a.svc.Events == nil {
		return nil, herr(sdk.ErrUnavailable, "events are not available")
	}
	in, err := decodeArgs[sdk.EventEmitArgs](args)
	if err != nil {
		return nil, herr(sdk.ErrInvalidArgument, "%v", err)
	}
	i := slices.IndexFunc(e.manifest.Emits, func(d sdk.EventDecl) bool { return d.Name == in.Name })
	if i < 0 {
		return nil, herr(sdk.ErrInvalidArgument, "event %q is not declared in the manifest's emits", in.Name)
	}
	decl := e.manifest.Emits[i]
	if len(in.Payload) == 0 || len(in.Payload) > sdk.MaxEventPayloadBytes {
		return nil, herr(sdk.ErrInvalidArgument, "payload must be 1 to %d bytes", sdk.MaxEventPayloadBytes)
	}
	if len(in.Key) > sdk.MaxEventKeyBytes {
		return nil, herr(sdk.ErrInvalidArgument, "key is over %d bytes", sdk.MaxEventKeyBytes)
	}
	if strings.ContainsRune(in.Key, 0) {
		return nil, herr(sdk.ErrInvalidArgument, "key holds the character \\u0000")
	}
	hop := eventHop(ctx)
	if hop >= sdk.MaxEventHops {
		return nil, herr(sdk.ErrInvalidArgument, "events emitted from event handlers stop after %d links", sdk.MaxEventHops)
	}
	sch, err := eventSchema(e.plugin, decl)
	if err != nil {
		return nil, herr(sdk.ErrInternal, "the schema of %s cannot be compiled", in.Name)
	}
	if err := pluginevents.Validate(sch, in.Payload); err != nil {
		return nil, herr(sdk.ErrInvalidArgument, "payload does not match the schema of %s: %v", in.Name, err)
	}
	if err := jsonbSafe(in.Payload); err != nil {
		return nil, herr(sdk.ErrInvalidArgument, "payload cannot be stored: %v", err)
	}
	public, changed, err := pluginevents.StripPersonal(decl.Schema, in.Payload)
	if err != nil {
		return nil, herr(sdk.ErrInternal, "the payload of %s cannot be prepared", in.Name)
	}
	if !changed {
		public = nil
	}
	ev := pluginevents.Emitted{Emitter: e.plugin, Name: in.Name, Key: in.Key, Payload: in.Payload, Public: public, Hop: hop}

	if buf, ok := ctx.Value(emitBufKey{}).(*emitBuffer); ok {
		stored, room := buf.add(ev)
		if !room {
			return nil, herr(sdk.ErrRateLimited, "a call may emit at most %d events", maxEmitsPerCall)
		}
		return sdk.EventEmitResult{Stored: stored}, nil
	}
	// No buffering call around this one (the admin bridge): the call is its
	// own unit, so the event is published now.
	stored, err := a.svc.Events.Publish(ctx, ev)
	if err != nil {
		a.log.Warn("plugin event not stored", "plugin", e.plugin, "event", in.Name, "error", err)
		return nil, herr(sdk.ErrInternal, "the event could not be stored")
	}
	return sdk.EventEmitResult{Stored: stored}, nil
}
