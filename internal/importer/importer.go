package importer

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"

	"chakshu/internal/adapter"
	"chakshu/internal/event"
	"chakshu/internal/store"
)

// ImportStats tracks files and calls ingested during an import run.
type ImportStats struct {
	FilesProcessed int
	CallsImported  int
	FilesSkipped   int
}

// ImportPath scans a file or directory and ingests matching agent transcripts into the store.
func ImportPath(st *store.Store, root string, targetAgent string) (ImportStats, error) {
	var stats ImportStats

	adapters := adapter.All()
	if targetAgent != "" {
		var filtered []adapter.Adapter
		for _, ad := range adapters {
			if strings.EqualFold(ad.Name(), targetAgent) {
				filtered = append(filtered, ad)
			}
		}
		adapters = filtered
	}

	info, err := os.Stat(root)
	if err != nil {
		return stats, err
	}

	importFile := func(path string) error {
		var matchedAdapter adapter.Adapter
		for _, ad := range adapters {
			if ad.Match(path) {
				matchedAdapter = ad
				break
			}
		}
		if matchedAdapter == nil {
			stats.FilesSkipped++
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		reader := bufio.NewReader(f)
		var calls []event.ToolCall
		var offset int64

		for {
			line, err := reader.ReadBytes('\n')
			offset += int64(len(line))
			if len(line) > 0 {
				parsed := matchedAdapter.Parse(line)
				if len(parsed) > 0 {
					// Ensure Source and SessionID are populated if available
					sessionID := ""
					if s, ok := matchedAdapter.(interface{ SessionID(string) string }); ok {
						sessionID = s.SessionID(path)
					}
					for i := range parsed {
						parsed[i].Source = path
						if parsed[i].SessionID == "" {
							parsed[i].SessionID = sessionID
						}
						if matchedAdapter.Name() == "gemini" && parsed[i].SessionID != "" && !strings.Contains(parsed[i].ID, parsed[i].SessionID) {
							parsed[i].ID = parsed[i].SessionID + "-" + parsed[i].ID
						}
					}
					calls = append(calls, parsed...)
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
		}

		if len(calls) > 0 {
			if err := st.Commit(path, calls, offset); err != nil {
				return err
			}
			stats.CallsImported += len(calls)
		}
		stats.FilesProcessed++
		return nil
	}

	if !info.IsDir() {
		return stats, importFile(root)
	}

	err = filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if fi.IsDir() {
			return nil
		}
		return importFile(path)
	})

	return stats, err
}
