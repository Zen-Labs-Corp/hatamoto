//go:build wasip1

// Command answersrewrite is the test plugin of answers.rewrite: its behaviour
// is picked by the plugin config key "mode"; "busy" spins for the config key
// "busy_ms" milliseconds first.
package main

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/extism/go-pdk"
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func main() {}

func init() {
	guest.OnFilter(sdk.AnswersRewriteF, func(v sdk.AnswersRewriteValue) (sdk.AnswersRewriteValue, error) {
		mode, _ := guest.Config("mode")
		switch mode {
		case "echo":
			echo(&v)
		case "busy": // a busy loop, not a sleep: Extism stops the guest only while guest code runs
			ms, _ := strconv.Atoi(mustConfig("busy_ms"))
			for end := time.Now().Add(time.Duration(ms) * time.Millisecond); time.Now().Before(end); {
			}
			echo(&v)
		case "error":
			return v, errors.New("boom")
		case "error-echo": // an upstream error that quotes its input
			return v, errors.New("400 Bad Request: " + v.Sentences[0].Text)
		case "trap":
			panic("trap")
		case "empty":
			v.Rewrites = nil
		case "oversize":
			v.Rewrites = []sdk.RewriteText{{ID: v.Sentences[0].ID, Text: strings.Repeat("a", sdk.MaxRewriteTextBytes+1)}}
		case "noisy":
			noisy(&v)
		}
		return v, nil
	})
}

func mustConfig(key string) string {
	val, _ := guest.Config(key)
	return val
}

// echo rewrites every sentence to "Rewritten: " + its text.
func echo(v *sdk.AnswersRewriteValue) {
	v.Rewrites = nil
	for _, s := range v.Sentences {
		v.Rewrites = append(v.Rewrites, sdk.RewriteText{ID: s.ID, Text: "Rewritten: " + s.Text})
	}
}

// noisy answers the way a careless provider might: an unknown id, a repeated
// id, control characters and runs of spaces, an unchanged sentence and markup.
// It expects four sentences.
func noisy(v *sdk.AnswersRewriteValue) {
	s := v.Sentences
	v.Rewrites = []sdk.RewriteText{
		{ID: "zz", Text: "Not asked for."},
		{ID: s[0].ID, Text: "A one."},
		{ID: s[0].ID, Text: "A two."},
		{ID: s[1].ID, Text: "\x00\x07Line\none \t  two\x1b  "},
		{ID: s[2].ID, Text: s[2].Text},
		{ID: s[3].ID, Text: "See <a href=\"https://other.example/\">here</a> & <b>now</b>."},
	}
}

// filterAnswersRewrite answers the raw-* modes with output the typed handler
// cannot produce; every other mode goes through guest.Run.
//
//go:wasmexport filter_answers_rewrite
func filterAnswersRewrite() int32 {
	mode, _ := guest.Config("mode")
	switch mode {
	case "raw-text":
		pdk.OutputString("rewrites: not json")
		return 0
	case "raw-type":
		pdk.OutputString(`{"rewrites":"x"}`)
		return 0
	case "raw-many": // more array elements than the shape check allows
		pdk.OutputString(`{"rewrites":[` + strings.TrimSuffix(strings.Repeat(`{"id":"s1","text":"A."},`, 65), ",") + `]}`)
		return 0
	case "raw-deep":
		pdk.OutputString(`{"rewrites":[[[[[[]]]]]]}`)
		return 0
	}
	return guest.Run(sdk.AnswersRewriteF.Export())
}
