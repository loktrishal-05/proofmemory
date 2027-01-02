package contextfit

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func approvedDocuments(repo string) []string {
	if repo == "" {
		return nil
	}
	dir := store.StandardsDir(repo)
	if err := safepath.Check(dir); err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var documents []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > store.MaxStandardSize {
			continue
		}
		file, err := safepath.Open(filepath.Join(dir, entry.Name()), os.O_RDONLY)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(file, store.MaxStandardSize+1))
		file.Close()
		if err == nil && len(data) <= store.MaxStandardSize {
			documents = append(documents, strings.Join(strings.Fields(string(data)), " "))
		}
	}
	return documents
}

func matchesStandard(documents []string, text string) bool {
	excerpt := strings.Join(strings.Fields(text), " ")
	if excerpt == "" {
		return false
	}
	for _, document := range documents {
		if strings.Contains(document, excerpt) {
			return true
		}
	}
	return false
}
