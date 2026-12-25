package admin

import (
	"strconv"

	"hatamoto.dev/core/internal/seopanel"
)

// maxAnswerFixes caps the Fixes list of the page detail.
const maxAnswerFixes = 8

// maxVaguePhrases is how many distinct vague phrases get their own fix line.
const maxVaguePhrases = 3

// answerSentence is one scored sentence of the page detail. Kind and Label are
// the hm/badge fields, so the estimate is never colour alone.
type answerSentence struct {
	Kind, Label string
	Text, Why   string
}

// answerPara is one paragraph of the page text.
type answerPara struct{ Sentences []answerSentence }

// answerParas groups the scored sentences by source paragraph, in body order.
func answerParas(qa seopanel.Quotability) []answerPara {
	var out []answerPara
	last := -1
	for _, s := range qa.Sentences {
		if len(out) == 0 || s.Para != last {
			out = append(out, answerPara{})
			last = s.Para
		}
		kind, label := "warning", "Likely skipped"
		if s.Quotable {
			kind, label = "success", "Likely quoted"
		}
		p := &out[len(out)-1]
		p.Sentences = append(p.Sentences, answerSentence{Kind: kind, Label: label, Text: s.Text, Why: reasonText(s)})
	}
	return out
}

// reasonText says in plain words why a sentence was scored the way it was.
func reasonText(s seopanel.Sentence) string {
	switch s.Reason {
	case seopanel.ReasonNumber:
		return "Has a number"
	case seopanel.ReasonDate:
		return "Has a date"
	case seopanel.ReasonNamed:
		return "Names someone or something"
	case seopanel.ReasonDefinition:
		return "Defines a term"
	case seopanel.ReasonVague:
		return "Vague: \"" + s.Phrase + "\""
	case seopanel.ReasonTooShort:
		return "Too short to quote on its own"
	case seopanel.ReasonTooLong:
		return "Too long to quote whole"
	case seopanel.ReasonNoFact:
		return "No number, date or name"
	}
	return ""
}

// sentenceCount is "1 sentence" or "N sentences".
func sentenceCount(n int) string {
	if n == 1 {
		return "1 sentence"
	}
	return strconv.Itoa(n) + " sentences"
}

// answerFixes derives the rule-based fixes: one line per vague phrase (the
// first few), one per other skip reason, then the failing page-level answer
// checks (question headings, short direct answers, opening summary).
func answerFixes(qa seopanel.Quotability, body string) []string {
	if !qa.HasText() {
		return nil
	}
	var phrases []string
	vague := map[string]int{}
	var tooLong, noFact, tooShort int
	for _, s := range qa.Sentences {
		switch s.Reason {
		case seopanel.ReasonVague:
			if vague[s.Phrase] == 0 {
				phrases = append(phrases, s.Phrase)
			}
			vague[s.Phrase]++
		case seopanel.ReasonTooLong:
			tooLong++
		case seopanel.ReasonNoFact:
			noFact++
		case seopanel.ReasonTooShort:
			tooShort++
		}
	}
	var out []string
	for i, p := range phrases {
		if i == maxVaguePhrases {
			break
		}
		out = append(out, "Replace \""+p+"\" with a number, a date or a name ("+sentenceCount(vague[p])+").")
	}
	if tooLong > 0 {
		out = append(out, "Split "+strconv.Itoa(tooLong)+" long "+plural(tooLong, "sentence", "sentences")+" into shorter ones, one fact each.")
	}
	if noFact > 0 {
		out = append(out, "Add a number, a date or a name to "+sentenceCount(noFact)+" that "+plural(noFact, "states", "state")+" no fact.")
	}
	if tooShort > 0 {
		out = append(out, "Expand "+strconv.Itoa(tooShort)+" very short "+plural(tooShort, "sentence", "sentences")+" into full statements.")
	}
	panel := seopanel.Build(seopanel.Input{Content: body, Mode: seopanel.ModeBody, NoKeyword: true, NoLLMs: true})
	for _, c := range panel.Answer {
		if c.Status == seopanel.CheckPass {
			continue
		}
		switch c.ID {
		case "question-headings", "direct-answers", "lead":
			out = append(out, c.Message)
		}
	}
	if len(out) > maxAnswerFixes {
		out = out[:maxAnswerFixes]
	}
	return out
}
