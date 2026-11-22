package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Format says what format a file is in: the explicit one if given ("json" or
// "csv"), which overrides a contradicting extension, otherwise the extension's
// (.json or .csv, case-insensitive).
func Format(path, explicit string) (string, error) {
	explicit = strings.ToLower(explicit)
	switch explicit {
	case "json", "csv":
		return explicit, nil
	case "":
	default:
		return "", fmt.Errorf("unknown format %q: use json or csv", explicit)
	}
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".json":
		return "json", nil
	case ".csv":
		return "csv", nil
	case ".jsonl", ".ndjson":
		return "", fmt.Errorf("%s: JSON Lines is not supported yet (expected a JSON array of objects)", path)
	}
	return "", fmt.Errorf("%s: cannot tell the format from the extension; use -format json or -format csv", path)
}

// Check is a cheap look before loading anything: the format is valid, the file
// can be opened and its format can be told. It catches the usual command-line
// mistakes at once; problems inside the file only show up when it is loaded.
func Check(path, explicit string) error {
	if _, err := validExplicit(explicit); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	f.Close()
	_, err = Format(path, explicit)
	return err
}

func validExplicit(explicit string) (string, error) {
	switch e := strings.ToLower(explicit); e {
	case "", "json", "csv":
		return e, nil
	default:
		return "", fmt.Errorf("unknown format %q: use json or csv", e)
	}
}

// Open reads a data file into memory, in the format Format picks.
func Open(path, explicit string) (*Source, error) {
	explicit, err := validExplicit(explicit)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	format, err := Format(path, explicit)
	if err != nil {
		return nil, err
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
