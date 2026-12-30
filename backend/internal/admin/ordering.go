package admin

import (
	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
)

// orderNode is one row of a sibling-ordered tree: its parent, in display order.
type orderNode struct {
	ID     uuid.UUID
	Parent *uuid.UUID
}

// orderPlan is where a move puts a row: under Parent (Clear: at the top
// level) at the 1-based Position among its new siblings; 0 means last.
type orderPlan struct {
	Parent   *uuid.UUID
	Clear    bool
	Position int
}

func sameID(a, b *uuid.UUID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// siblingsOf lists the nodes under parent, keeping the display order.
func siblingsOf(all []orderNode, parent *uuid.UUID) []orderNode {
	var out []orderNode
	for _, n := range all {
		if sameID(n.Parent, parent) {
			out = append(out, n)
		}
	}
	return out
}

// planMove turns a button (up, down, indent, outdent) into a move of id within
// all (the rows in display order). ok is false when the button does nothing:
// the first row cannot go up, a top-level row cannot be outdented.
//
// Indent makes the row the last child of the sibling above it; outdent puts it
// under its grandparent, right after the parent it leaves.
func planMove(op string, all []orderNode, id uuid.UUID) (orderPlan, bool) {
	var self *orderNode
	for i := range all {
		if all[i].ID == id {
			self = &all[i]
		}
	}
	if self == nil {
		return orderPlan{}, false
	}
	mine := siblingsOf(all, self.Parent)
	idx := 0
	for i, n := range mine {
		if n.ID == id {
			idx = i
		}
	}
	switch op {
	case "up":
		if idx > 0 {
			return orderPlan{Position: idx}, true
		}
	case "down":
		if idx < len(mine)-1 {
			return orderPlan{Position: idx + 2}, true
		}
	case "indent":
		if idx > 0 {
			prev := mine[idx-1].ID
			return orderPlan{Parent: &prev}, true
		}
	case "outdent":
		if self.Parent == nil {
			return orderPlan{}, false
		}
		var par *orderNode
		for i := range all {
			if all[i].ID == *self.Parent {
				par = &all[i]
			}
		}
		if par == nil {
			return orderPlan{Clear: true}, true
		}
		pidx := 0
		for i, n := range siblingsOf(all, par.Parent) {
			if n.ID == par.ID {
				pidx = i
			}
		}
		return orderPlan{Parent: par.Parent, Clear: par.Parent == nil, Position: pidx + 2}, true
	}
	return orderPlan{}, false
}

// Admin text of the move buttons and move flashes of the Order page and the term list.
var (
	msgOrderUp             = i18n.AM("admin.order.up", "Up")
	msgOrderDown           = i18n.AM("admin.order.down", "Down")
	msgOrderIndent         = i18n.AM("admin.order.indent", "Indent")
	msgOrderOutdent        = i18n.AM("admin.order.outdent", "Outdent")
	msgOrderMoveUp         = i18n.AM("admin.order.move_up", "Move {name} up")
	msgOrderMoveDown       = i18n.AM("admin.order.move_down", "Move {name} down")
	msgOrderMoveIndentEnt  = i18n.AM("admin.order.move_indent_entry", "Move {name} in under the entry above")
	msgOrderMoveIndentTerm = i18n.AM("admin.order.move_indent_term", "Move {name} in under the term above")
	msgOrderMoveOutdent    = i18n.AM("admin.order.move_outdent", "Move {name} out to its parent's level")
	msgOrderWhyUp          = i18n.AM("admin.order.why_up", "Already first among its siblings.")
	msgOrderWhyDown        = i18n.AM("admin.order.why_down", "Already last among its siblings.")
	msgOrderWhyIndentEnt   = i18n.AM("admin.order.why_indent_entry", "There is no entry above at the same level to move under.")
	msgOrderWhyIndentTerm  = i18n.AM("admin.order.why_indent_term", "There is no term above at the same level to move under.")
	msgOrderWhyOutdent     = i18n.AM("admin.order.why_outdent", "Already at the top level.")
	msgOrderCannotMove     = i18n.AM("admin.order.cannot_move", "{name} cannot move that way.")
	msgOrderNotMoved       = i18n.AM("admin.order.not_moved", "“{name}” was not moved: {reason}")
	msgOrderMoved          = i18n.AM("admin.order.moved", "{name} moved to position {pos} of {total}.")
)

// moveOp is one button of the Order page and the term list. Entry and term
// differ only in the indent wording; each sentence is a whole id. WhyID is the
// English label, a markup token for the element id of the disabled reason.
type moveOp struct{ Op, Label, WhyID, AriaEntry, AriaTerm, WhyEntry, WhyTerm string }

// moveOps are the buttons, in the order they are drawn.
var moveOps = []moveOp{
	{"up", msgOrderUp, "Up", msgOrderMoveUp, msgOrderMoveUp, msgOrderWhyUp, msgOrderWhyUp},
	{"down", msgOrderDown, "Down", msgOrderMoveDown, msgOrderMoveDown, msgOrderWhyDown, msgOrderWhyDown},
	{"indent", msgOrderIndent, "Indent", msgOrderMoveIndentEnt, msgOrderMoveIndentTerm, msgOrderWhyIndentEnt, msgOrderWhyIndentTerm},
	{"outdent", msgOrderOutdent, "Outdent", msgOrderMoveOutdent, msgOrderMoveOutdent, msgOrderWhyOutdent, msgOrderWhyOutdent},
}

// moveButton is the visible move button of a row named name, for an entry or (term) a term.
// It carries the reason of the "nothing to do" case; the caller clears it when the move is
// possible and sets Post and Fields.
func moveButton(l i18n.Localizer, op moveOp, term bool, name string) ui.Action {
	aria, why := op.AriaEntry, op.WhyEntry
	if term {
		aria, why = op.AriaTerm, op.WhyTerm
	}
	return ui.Action{Label: l.T(op.Label), WhyID: op.WhyID, Button: true, AriaLabel: l.T(aria, i18n.A("name", name)), Reason: l.T(why)}
}
