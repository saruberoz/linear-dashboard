package store

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCachedReadsOnceUntilAWrite(t *testing.T) {
	var c readCache
	db := 1
	reads := 0
	read := func() (int, error) { reads++; return db, nil }

	for range 3 {
		if v, _ := cached(&c, "k", read); v != 1 {
			t.Fatalf("got %d, want 1", v)
		}
	}
	if reads != 1 {
		t.Fatalf("read ran %d times before any write, want 1", reads)
	}

	db = 2
	c.changed()
	if v, _ := cached(&c, "k", read); v != 2 {
		t.Fatalf("after a write got %d, want 2", v)
	}
}

func TestCachedDropsAReadAWriteOverlapped(t *testing.T) {
	var c readCache
	db := 1
	// The write lands while the read is in flight: the read saw the old value.
	v, _ := cached(&c, "k", func() (int, error) { old := db; db = 2; c.changed(); return old, nil })
	if v != 1 {
		t.Fatalf("in-flight read got %d, want the 1 it read", v)
	}
	if v, _ := cached(&c, "k", func() (int, error) { return db, nil }); v != 2 {
		t.Fatalf("next read got %d, want 2: the overlapped result was kept", v)
	}
}

func TestCachedKeepsNoErrors(t *testing.T) {
	var c readCache
	if _, err := cached(&c, "k", func() (int, error) { return 0, errors.New("down") }); err == nil {
		t.Fatal("want the read's error")
	}
	if v, err := cached(&c, "k", func() (int, error) { return 7, nil }); err != nil || v != 7 {
		t.Fatalf("after a failed read got %d, %v; want 7", v, err)
	}
}

// Every Store method that writes must clear the read cache, or pages keep
// showing what was there before the write.
func TestEveryWriteClearsTheCache(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Body == nil || !fn.Name.IsExported() {
				continue
			}
			body := string(src[fset.Position(fn.Body.Pos()).Offset:fset.Position(fn.Body.End()).Offset])
			writes := strings.Contains(body, "BeginFunc") || strings.Contains(body, ".Exec(") ||
				strings.Contains(body, "INSERT") || strings.Contains(body, "UPDATE") || strings.Contains(body, "DELETE")
			if !writes {
				continue
			}
			checked++
			if !strings.Contains(body, "defer s.cache.changed()") {
				t.Errorf("%s writes to the database but does not defer s.cache.changed()", fn.Name.Name)
			}
		}
	}
	if checked < 12 {
		t.Fatalf("found %d write methods, want at least 12: the check no longer sees them", checked)
	}
}
