package core_test

import (
	"reflect"
	"testing"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/core"
)

type listDiffRow struct {
	ID    string
	Value int
}

func TestDiffByIDReportsUpsertsRemovalsAndOrder(t *testing.T) {
	rowID := func(row listDiffRow) string { return row.ID }
	same := func(a, b listDiffRow) bool { return a.Value == b.Value }
	prev := []listDiffRow{{ID: "a", Value: 1}, {ID: "b", Value: 2}, {ID: "c", Value: 3}}
	next := []listDiffRow{{ID: "b", Value: 2}, {ID: "d", Value: 4}, {ID: "a", Value: 1}}

	upserts, removals, order := core.DiffByID(prev, next, rowID, same)
	if !reflect.DeepEqual(upserts, []listDiffRow{{ID: "d", Value: 4}}) {
		t.Fatalf("upserts = %v", upserts)
	}
	if !reflect.DeepEqual(removals, []string{"c"}) {
		t.Fatalf("removals = %v", removals)
	}
	if !reflect.DeepEqual(order, []string{"b", "d", "a"}) {
		t.Fatalf("order = %v", order)
	}
}

func TestDiffByIDDetectsChangesAndIgnoresOrderOnlyChanges(t *testing.T) {
	rowID := func(row listDiffRow) string { return row.ID }
	same := func(a, b listDiffRow) bool { return a.Value == b.Value }
	prev := []listDiffRow{{ID: "a", Value: 1}, {ID: "b", Value: 2}}
	next := []listDiffRow{{ID: "b", Value: 2}, {ID: "a", Value: 9}}

	upserts, removals, order := core.DiffByID(prev, next, rowID, same)
	if !reflect.DeepEqual(upserts, []listDiffRow{{ID: "a", Value: 9}}) {
		t.Fatalf("upserts = %v", upserts)
	}
	if len(removals) != 0 {
		t.Fatalf("removals = %v, want none", removals)
	}
	if !reflect.DeepEqual(order, []string{"b", "a"}) {
		t.Fatalf("order = %v", order)
	}

	// Reordering alone must not create an upsert.
	upserts, removals, order = core.DiffByID(
		[]listDiffRow{{ID: "a", Value: 1}, {ID: "b", Value: 2}},
		[]listDiffRow{{ID: "b", Value: 2}, {ID: "a", Value: 1}},
		rowID, same,
	)
	if len(upserts) != 0 || len(removals) != 0 {
		t.Fatalf("reorder produced upserts=%v removals=%v", upserts, removals)
	}
	if !reflect.DeepEqual(order, []string{"b", "a"}) {
		t.Fatalf("reorder order = %v", order)
	}
}

func TestDiffByIDEmptyNextKeepsNonNilOrder(t *testing.T) {
	rowID := func(row listDiffRow) string { return row.ID }
	same := func(a, b listDiffRow) bool { return a.Value == b.Value }
	prev := []listDiffRow{{ID: "a", Value: 1}, {ID: "b", Value: 2}}

	upserts, removals, order := core.DiffByID(prev, nil, rowID, same)
	if len(upserts) != 0 {
		t.Fatalf("upserts = %v, want none", upserts)
	}
	if !reflect.DeepEqual(removals, []string{"a", "b"}) {
		t.Fatalf("removals = %v", removals)
	}
	if order == nil || len(order) != 0 {
		t.Fatalf("order = %#v, want non-nil empty slice", order)
	}
}

func TestDiffByIDGenericKeys(t *testing.T) {
	type intRow struct {
		Key int
		Val string
	}
	prev := []intRow{{1, "one"}, {2, "two"}}
	next := []intRow{{2, "TWO"}, {3, "three"}}
	upserts, removals, order := core.DiffByID(
		prev, next,
		func(row intRow) int { return row.Key },
		func(a, b intRow) bool { return a.Val == b.Val },
	)
	if !reflect.DeepEqual(upserts, []intRow{{2, "TWO"}, {3, "three"}}) {
		t.Fatalf("upserts = %v", upserts)
	}
	if !reflect.DeepEqual(removals, []int{1}) {
		t.Fatalf("removals = %v", removals)
	}
	if !reflect.DeepEqual(order, []int{2, 3}) {
		t.Fatalf("order = %v", order)
	}
}
