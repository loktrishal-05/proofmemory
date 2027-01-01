package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func writeNotes(repo, writer string) error {
	if err := os.WriteFile(filepath.Join(repo, writer+".ready"), nil, 0600); err != nil {
		return err
	}
	for i := range 10 {
		entry := jsjson.New("type", "note", "writer", writer, "i", i)
		if _, err := store.Record(repo, entry, nil); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	if err := writeNotes(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
