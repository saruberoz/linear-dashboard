package store

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"linear-dashboard/backend/internal/report"
)

// writeChanges brings the stored workspace from stored to ds by writing only the
// rows that differ, instead of rewriting every table. It returns how many rows
// it wrote or deleted.
func writeChanges(ctx context.Context, tx pgx.Tx, stored, ds *report.Dataset) (int, error) {
	before := copies(stored)
	b := &pgx.Batch{}
	for i, after := range copies(ds) {
		upserts, deletes := diffRows(before[i], after)
		cols := strings.Join(after.columns, ", ")
		marks := placeholders(len(after.columns))
		for _, row := range upserts {
			b.Queue("UPSERT INTO "+after.table+" ("+cols+") VALUES ("+marks+")", row...)
		}
		where := make([]string, after.keys)
		for k := range where {
			where[k] = fmt.Sprintf("%s = $%d", after.columns[k], k+1)
		}
		for _, key := range deletes {
			b.Queue("DELETE FROM "+after.table+" WHERE "+strings.Join(where, " AND "), key...)
		}
	}
	if b.Len() == 0 {
		return 0, nil
	}
	res := tx.SendBatch(ctx, b)
	for range b.Len() {
		if _, err := res.Exec(); err != nil {
			_ = res.Close()
			return 0, fmt.Errorf("writing changed rows: %w", err)
		}
	}
	return b.Len(), res.Close()
}

// diffRows returns the rows of after that are new or changed, and the keys of
// the rows of before that after no longer has.
func diffRows(before, after tableCopy) (upserts, deletes [][]any) {
	old := make(map[string][]any, len(before.rows))
	for _, row := range before.rows {
		old[rowKey(row, before.keys)] = row
	}
	for _, row := range after.rows {
		k := rowKey(row, after.keys)
		if prev, ok := old[k]; !ok || !sameRow(prev, row) {
			upserts = append(upserts, row)
		}
		delete(old, k)
	}
	for _, row := range old {
		deletes = append(deletes, row[:before.keys])
	}
	return upserts, deletes
}

func rowKey(row []any, keys int) string {
	parts := make([]string, keys)
	for i := range parts {
		parts[i] = fmt.Sprint(row[i])
	}
	return strings.Join(parts, "\x00")
}

func sameRow(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameValue(a[i], b[i]) {
			return false
		}
	}
	return true
}

// sameValue compares times by instant, since a time read back from the store
// carries a different location than the one it was written with.
func sameValue(a, b any) bool {
	switch x := a.(type) {
	case time.Time:
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	case *time.Time:
		y, ok := b.(*time.Time)
		return ok && (x == nil) == (y == nil) && (x == nil || x.Equal(*y))
	}
	return reflect.DeepEqual(a, b)
}

func placeholders(n int) string {
	p := make([]string, n)
	for i := range p {
		p[i] = fmt.Sprintf("$%d", i+1)
	}
	return strings.Join(p, ", ")
}
