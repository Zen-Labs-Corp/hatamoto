// Package observe stands in for github.com/dylibso/observe-sdk/go, which
// github.com/extism/go-sdk imports for optional wasm tracing. Hatamoto never
// sets extism's ObserveAdapter, so the tracing code never runs, but the real
// module still links in protobuf, the OpenTelemetry protos and a C++
// demangler (about 2 MB). backend/go.mod replaces the module with this one.
//
// Only the names extism uses are declared. NewTraceCtx fails, so a caller
// that did set an adapter gets an error from extism.NewPlugin instead of
// silently running without traces.
package observe

import (
	"context"
	"errors"

	"github.com/tetratelabs/wazero"
)

// AdapterBase is the type of extism's PluginConfig.ObserveAdapter.
type AdapterBase struct{}

// Options is the type of extism's PluginConfig.ObserveOptions.
type Options struct{}

// TraceCtx is a per-plugin trace; this build never creates one.
type TraceCtx struct{}

// NewTraceCtx always fails: tracing is not built in.
func (a *AdapterBase) NewTraceCtx(context.Context, wazero.Runtime, []byte, *Options) (*TraceCtx, error) {
	return nil, errors.New("observe-sdk tracing is not built into hatamoto")
}

// Finish does nothing.
func (t *TraceCtx) Finish() {}
