package server

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/siteconfig"
)

const chartsExtra = `{"embedProviders":[{"name":"Charts","link":"https://charts.example.org/c/{id}","player":"https://charts.example.org/c/{id}","enabled":true}]}`

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestApplyEmbedProviders(t *testing.T) {
	prev := entity.EmbedProviders()
	t.Cleanup(func() { entity.SetEmbedProviders(prev) })
	ctx := context.Background()

	get := func(context.Context) (*siteconfig.Config, error) {
		return &siteconfig.Config{ThemeExtra: jsontext.Value(chartsExtra)}, nil
	}
	applyEmbedProviders(ctx, get, quietLog())
	if !entity.IframeSrcAllowed("https://charts.example.org/c/1") {
		t.Error("the stored provider is not live")
	}
	if entity.IframeSrcAllowed("https://www.youtube-nocookie.com/embed/abc") {
		t.Error("YouTube is still allowed though the stored list leaves it out")
	}

	failing := func(context.Context) (*siteconfig.Config, error) { return nil, errors.New("down") }
	entity.SetEmbedProviders(entity.DefaultEmbedProviders())
	applyEmbedProviders(ctx, failing, quietLog())
	if !entity.IframeSrcAllowed("https://www.youtube-nocookie.com/embed/abc") {
		t.Error("a failed read changed the providers")
	}
}

func TestRunEmbedProvidersReload(t *testing.T) {
	prev := entity.EmbedProviders()
	t.Cleanup(func() { entity.SetEmbedProviders(prev) })
	entity.SetEmbedProviders(entity.DefaultEmbedProviders())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ticked := make(chan struct{}, 1)
	get := func(context.Context) (*siteconfig.Config, error) {
		select {
		case ticked <- struct{}{}:
		default:
		}
		return &siteconfig.Config{ThemeExtra: jsontext.Value(chartsExtra)}, nil
	}
	done := make(chan struct{})
	go func() { runEmbedProvidersReload(ctx, time.Millisecond, get, quietLog()); close(done) }()
	select {
	case <-ticked:
	case <-time.After(5 * time.Second):
		t.Fatal("the reload never ran")
	}
	cancel()
	<-done
	if !entity.IframeSrcAllowed("https://charts.example.org/c/1") {
		t.Error("the reload did not apply the stored list")
	}
}
