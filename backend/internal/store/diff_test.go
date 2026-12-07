package store

import (
	"slices"
	"testing"
	"time"
)

func TestDiffRowsWritesOnlyWhatChanged(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	jakarta := at.In(time.FixedZone("WIB", 7*3600))
	est := func(v float64) *float64 { return &v }
	before := tableCopy{table: "issues", keys: 1, rows: [][]any{
		{"same", est(3), at},
		{"changed", est(3), at},
		{"gone", est(1), at},
		{"tz", est(2), &at},
	}}
	after := tableCopy{table: "issues", keys: 1, rows: [][]any{
		{"same", est(3), at},
		{"changed", est(5), at},
		{"new", est(8), at},
		{"tz", est(2), &jakarta}, // the same instant read back in another zone
	}}
	upserts, deletes := diffRows(before, after)
	var ids []string
	for _, r := range upserts {
		ids = append(ids, r[0].(string))
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"changed", "new"}) {
		t.Errorf("upserts %v, want [changed new]", ids)
	}
	if len(deletes) != 1 || len(deletes[0]) != 1 || deletes[0][0] != "gone" {
		t.Errorf("deletes %v, want [[gone]]", deletes)
	}
}

func TestDiffRowsKeysLinkTablesOnBothColumns(t *testing.T) {
	before := tableCopy{table: "issue_labels", keys: 2, rows: [][]any{{"i1", "bug"}, {"i1", "ui"}}}
	after := tableCopy{table: "issue_labels", keys: 2, rows: [][]any{{"i1", "bug"}, {"i1", "api"}}}
	upserts, deletes := diffRows(before, after)
	if len(upserts) != 1 || upserts[0][1] != "api" {
		t.Errorf("upserts %v, want [[i1 api]]", upserts)
	}
	if len(deletes) != 1 || deletes[0][0] != "i1" || deletes[0][1] != "ui" {
		t.Errorf("deletes %v, want [[i1 ui]]", deletes)
	}
}
