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
	"tql/internal/connection"
	"tql/internal/source/memory"
)

// needFile checks there is something to open: a file, or generated rows. There
// is deliberately no default file.
func needFile(files []string, fakeRows int) error {
	if len(files) == 0 && fakeRows == 0 {
		return errors.New("no file given")
	}
	return nil
}

// connections makes one connection per file, in the order given, and the
// generated-rows connection last if asked for. Files get a quick look first
// (they exist, their format is known), so a typo in a command line fails at
// once with a plain message; what is inside a file is only read when it is
// listed, and a bad file shows up in the sidebar instead.
func connections(files []string, format string, fakeRows, fakeCols int, latency time.Duration) ([]connection.Connection, error) {
	var conns []connection.Connection
	for _, f := range files {
		if err := memory.Check(f, format); err != nil {
			return nil, err
		}
		conns = append(conns, connection.File(f, format))
	}
	if fakeRows > 0 {
		conns = append(conns, connection.Generated(fakeRows, fakeCols, latency))
	}
	return conns, nil
}

// usageHeader is the first line of the help text. It shows only the program's
// name: os.Args[0] is whatever path the program was started by, and under `go run`
// that is a temporary build directory.
func usageHeader(arg0 string) string {
	return fmt.Sprintf("usage: %s [flags] [file.json | file.csv]...", filepath.Base(arg0))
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
		fmt.Fprintln(os.Stderr, "Each file appears as its own connection in the sidebar.")
		fmt.Fprintln(os.Stderr)
		flag.PrintDefaults()
	}
	flag.Parse()

	files := flag.Args()
	if err := needFile(files, *fakeRows); err != nil {
		fmt.Fprintf(os.Stderr, "tql: %v\n\n", err)
		flag.Usage()
		os.Exit(2)
	}
	conns, err := connections(files, *format, *fakeRows, *fakeCols, *latency)
	if err != nil {
		fatal(err)
	}

	if _, err := tea.NewProgram(app.New(app.Options{Connections: conns, PageSize: *pageSize, OpenFirst: true})).Run(); err != nil {
		fatal(err)
	}
}
