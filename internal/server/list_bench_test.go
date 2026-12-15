package server

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamadhee/koppu/internal/store"
)

// The target is less than 100 ms for a directory with 10,000 files.
func BenchmarkReadDir(b *testing.B) {
	d := b.TempDir()
	for i := range 10000 {
		os.WriteFile(filepath.Join(d, fmt.Sprintf("File %d.txt", i)), nil, 0o644)
	}
	s, err := store.New([]store.Folder{{Name: "M", Path: d}})
	if err != nil {
		b.Fatal(err)
	}
	l, _ := s.Resolve("/M")
	for b.Loop() {
		list, err := l.ReadDir()
		if err != nil || len(list) != 10000 {
			b.Fatal(len(list), err)
		}
		sortEntries(list)
	}
}
