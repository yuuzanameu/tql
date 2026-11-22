// Command tql browses tabular data in the terminal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"tql/internal/app"
	"tql/internal/bench"
	"tql/internal/source"
	"tql/internal/source/fake"
	"tql/internal/source/memory"
)

// needFile checks there is something to open: a file, or generated rows. There
// is deliberately no default file.
func needFile(path string, fakeRows int) error {
	if path == "" && fakeRows == 0 {
		return errors.New("no file given")
	}
	return nil
}

// openSource returns the data to browse and a title for its tab.
func openSource(path, format string, fakeRows, fakeCols int, latency time.Duration) (source.Source, string, error) {
	if fakeRows > 0 {
		s := fake.New(fakeRows)
		s.Cols = fakeCols
		s.Latency = latency
		return s, "generated rows", nil
	}
	src, err := memory.Open(path, format)
	if err != nil {
		return nil, "", err
	}
	return src, filepath.Base(path), nil
}

// usageHeader is the first line of the help text. It shows only the program's
// name: os.Args[0] is whatever path the program was started by, and under `go run`
// that is a temporary build directory.
func usageHeader(arg0 string) string {
	return fmt.Sprintf("usage: %s [flags] [file.json | file.csv]", filepath.Base(arg0))
}

// fatal reports an error the way command-line tools do: one line, no timestamp.
func fatal(err error) {
	fmt.Fprintf(os.Stderr, "tql: %v\n", err)
	os.Exit(1)
}

func main() {
	format := flag.String("format", "", "file format: json or csv (default: from the file extension)")
	fakeRows := flag.Int("fake", 0, "browse N generated rows instead of a file (for development)")
	fakeCols := flag.Int("cols", 0, "number of columns for -fake (default 8); try 30 to scroll sideways")
	pageSize := flag.Int("page-size", bench.DefaultPageSize, "rows per page for non-local sources (10-500)")
	latency := flag.Duration("latency", 0, "artificial per-request latency for -fake, e.g. 150ms")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s\n\n", usageHeader(os.Args[0]))
		fmt.Fprintln(os.Stderr, "A .json file must hold an array of objects; a .csv file needs a header row.")
		fmt.Fprintln(os.Stderr)
		flag.PrintDefaults()
	}
	flag.Parse()

	path := flag.Arg(0)
	if err := needFile(path, *fakeRows); err != nil {
		fmt.Fprintf(os.Stderr, "tql: %v\n\n", err)
		flag.Usage()
		os.Exit(2)
	}
	src, title, err := openSource(path, *format, *fakeRows, *fakeCols, *latency)
	if err != nil {
		fatal(err)
	}

	if _, err := tea.NewProgram(app.New(bench.NewTab(title, src, *pageSize))).Run(); err != nil {
		fatal(err)
	}
}
