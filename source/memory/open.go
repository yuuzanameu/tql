package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Open reads a data file into memory. The format comes from the extension
// (.json or .csv, case-insensitive) unless it is given explicitly ("json" or
// "csv"), which also overrides a contradicting extension.
func Open(path, format string) (*Source, error) {
	format = strings.ToLower(format)
	if format != "" && format != "json" && format != "csv" {
		return nil, fmt.Errorf("unknown format %q: use json or csv", format)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	if format == "" {
		switch ext := strings.ToLower(filepath.Ext(path)); ext {
		case ".json":
			format = "json"
		case ".csv":
			format = "csv"
		case ".jsonl", ".ndjson":
			return nil, fmt.Errorf("%s: JSON Lines is not supported yet (expected a JSON array of objects)", path)
		default:
			return nil, fmt.Errorf("%s: cannot tell the format from the extension; use -format json or -format csv", path)
		}
	}

	var src *Source
	if format == "json" {
		src, err = FromJSON(file)
	} else {
		src, err = FromCSV(file)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return src, nil
}
