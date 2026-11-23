// Command tql browses tabular data in the terminal.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"tql/internal/app"
	"tql/internal/bench"
	"tql/internal/config"
	"tql/internal/connection"
	"tql/internal/keymap"
	"tql/internal/source/memory"
)

// loadConfig reads the settings file. A file at the default place is optional; one
// named with -config must exist.
func loadConfig(path string, explicit bool) (config.Config, error) {
	if path == "" {
		path, explicit = config.DefaultPath(), false
	}
	return config.Load(path, explicit)
}

// writeDefaultKeys makes the file's [keys.*] tables the program's defaults. The
// defaults, not the bindings in force: those include whatever the file already
// overrides, so an out-of-date file would write itself back unchanged.
func writeDefaultKeys(path string) error {
	return config.Store{Path: path}.WriteKeys(keymap.Default().TOML())
}

// motionInterval is the most often a mouse-motion event is handled: one per
// frame at 60 frames a second.
const motionInterval = 16 * time.Millisecond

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
	showKeys := flag.Bool("show-keys", false, "show what the terminal sends for each key you press (to find out why a key does nothing), and exit")
	debugKeys := flag.Bool("debug-keys", false, "show every key press in the footer as the terminal sent it and as tql reads it")
	printKeys := flag.Bool("print-keys", false, "print every key binding in force, as settings-file tables to copy and edit, and exit")
	writeKeys := flag.Bool("write-keys", false, "write the default key bindings into the settings file, replacing its [keys.*] tables (the old file is kept as .bak), and exit")
	configPath := flag.String("config", "", "settings file with saved connections (default: $XDG_CONFIG_HOME/tql/config.toml)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s\n\n", usageHeader(os.Args[0]))
		fmt.Fprintln(os.Stderr, "A .json file must hold an array of objects; a .csv file needs a header row.")
		fmt.Fprintln(os.Stderr, "Each file is listed in the Tables sidebar. With no file, tql opens empty.")
		fmt.Fprintln(os.Stderr, "Saved connections (Typesense servers) come from the settings file; see -config.")
		fmt.Fprintln(os.Stderr)
		flag.PrintDefaults()
	}
	flag.Parse()

	// With no file the app simply opens, empty; the usage text is only for -h and
	// -help (the flag package prints it and exits).
	if *showKeys {
		if err := runKeyShow(); err != nil {
			fatal(err)
		}
		return
	}
	files := flag.Args()
	cfg, err := loadConfig(*configPath, *configPath != "" && !*writeKeys) // -write-keys may create the file
	if err != nil {
		fatal(err)
	}
	km, err := cfg.Keymap()
	if err != nil {
		fatal(err)
	}
	if *printKeys {
		fmt.Print(km.TOML())
		return
	}
	if *writeKeys {
		path := *configPath
		if path == "" {
			path = config.DefaultPath()
		}
		if err := writeDefaultKeys(path); err != nil {
			fatal(err)
		}
		fmt.Printf("tql: key bindings written to %s (any [keys.*] there was replaced; the old file is %s.bak); edit them there\n", path, path)
		return
	}
	saved := cfg.Connections(os.Getenv)
	fileConns, err := connections(files, *format, *fakeRows, *fakeCols, *latency)
	if err != nil {
		fatal(err)
	}
	conns := append(saved, fileConns...) // saved connections first, as the sidebar lists them

	// The mouse reports far more motion than can be drawn; without this the hover
	// trails a quick pointer (see app.MotionThrottle).
	throttle := app.NewMotionThrottle(motionInterval)
	storePath := *configPath
	if storePath == "" {
		storePath = config.DefaultPath()
	}
	p := tea.NewProgram(
		app.New(app.Options{Connections: conns, PageSize: *pageSize, OpenFirst: true, Keymap: km, DebugKeys: *debugKeys, Store: config.Store{Path: storePath}, StorePath: storePath}),
		tea.WithFilter(throttle.Filter),
	)
	throttle.Attach(p)
	if _, err := p.Run(); err != nil {
		fatal(err)
	}
}
