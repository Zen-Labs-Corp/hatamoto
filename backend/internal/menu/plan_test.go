package menu

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestPlanItemsNested(t *testing.T) {
	plan, warnings, err := PlanItems([]ItemInput{
		{Key: "a", Label: "About", LinkType: LinkTypeCustom, URL: "/about"},
		{ParentKey: "a", Label: "Team", LinkType: LinkTypeCustom, URL: "/team"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := []int{plan[0].Parent, plan[1].Parent}; !slices.Equal(got, []int{-1, 0}) {
		t.Errorf("parents = %v, want [-1 0]", got)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestPlanItemsForwardParentKey(t *testing.T) {
	_, _, err := PlanItems([]ItemInput{
		{Label: "A", LinkType: LinkTypeNone},
		{ParentKey: "later", Label: "B", LinkType: LinkTypeNone},
		{Key: "later", Label: "C", LinkType: LinkTypeNone},
	})
	var ie *ItemError
	if !errors.As(err, &ie) || !strings.Contains(ie.Error(), "items[1]") {
		t.Fatalf("err = %v, want *ItemError naming items[1]", err)
	}
}

func TestPlanItemsBlankLabel(t *testing.T) {
	_, _, err := PlanItems([]ItemInput{{Label: "  ", LinkType: LinkTypeNone}})
	var ie *ItemError
	if !errors.As(err, &ie) {
		t.Fatalf("err = %v, want *ItemError", err)
	}
}

func TestPlanItemsNil(t *testing.T) {
	plan, warnings, err := PlanItems(nil)
	if err != nil || plan != nil || warnings == nil || len(warnings) != 0 {
		t.Errorf("got (%v, %#v, %v)", plan, warnings, err)
	}
}
