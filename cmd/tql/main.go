// Command tql browses tabular data in the terminal.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/app"
	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/config"
	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/queries"
	"github.com/yuuzanameu/tql/internal/source/memory"
	"github.com/yuuzanameu/tql/internal/state"
	"github.com/yuuzanameu/tql/internal/workspace"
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

// checkWorkspace fails at once for a workspace that is not there or cannot be read.
func checkWorkspace(spaces workspace.Dir, name string) error {
	if name == workspace.Default {
		return nil
	}
	all, err := spaces.List()
	if err != nil {
		return err
	}
	for _, e := range all {
		if e.Name == name {
			_, err := spaces.Load(name)
			return err
		}
	}
	return fmt.Errorf("there is no workspace called %s in %s", name, spaces.Path)
}

// usageHeader is the first line of the help text. It shows only the program's
// name: os.Args[0] is whatever path the program was started by, and under `go run`
// that is a temporary build directory.
func usageHeader(arg0 string) string {
	return fmt.Sprintf("usage: %s [flags] [file.json | file.csv]...", filepath.Base(arg0))
}

// devFlags work but are left out of the help: they generate rows to develop and
// test with.
var devFlags = map[string]bool{"fake": true, "cols": true, "latency": true}

// printFlags is flag.PrintDefaults without the development flags.
func printFlags(all *flag.FlagSet) {
	shown := flag.NewFlagSet("", flag.ContinueOnError)
	shown.SetOutput(all.Output())
	all.VisitAll(func(f *flag.Flag) {
		if !devFlags[f.Name] {
			shown.Var(f.Value, f.Name, f.Usage)
			// Var takes the value as it is now for the default.
			shown.Lookup(f.Name).DefValue = f.DefValue
		}
	})
	shown.PrintDefaults()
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
	printKeys := flag.Bool("print-keys", false, "print every key binding in force, as settings-file tables to copy and edit, and exit")
	writeKeys := flag.Bool("write-keys", false, "write the default key bindings into the settings file, replacing its [keys.*] tables (the old file is kept as .bak), and exit")
	inWorkspace := flag.String("workspace", "", "workspace to start in (default: the one you were last in)")
	configPath := flag.String("config", "", "settings file; the workspaces and queries folders are beside it (default: "+config.DefaultPath()+")")
	version := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s\n\n", usageHeader(os.Args[0]))
		fmt.Fprintln(os.Stderr, "A .json file must hold an array of objects; a .csv file needs a header row.")
		fmt.Fprintln(os.Stderr, "Each file opens in a workbench of its own. With no file, tql starts at home.")
		fmt.Fprintln(os.Stderr, "Saved connections (Typesense, Postgres) are listed at home; they are kept in the workspaces folder beside the settings file.")
		fmt.Fprintln(os.Stderr)
		printFlags(flag.CommandLine)
	}
	flag.Parse()
	// Before anything is read: a broken settings file must not hide the version.
	if *version {
		fmt.Println(versionLine())
		return
	}

	// With no file the app simply opens, empty; the usage text is only for -h and
	// -help (the flag package prints it and exits).
	files := flag.Args()
	path := *configPath
	if path == "" {
		path = config.DefaultPath()
	}
	spaces := workspace.Beside(path)
	notice := ""
	if !*printKeys && !*writeKeys {
		backup, err := config.MoveToWorkspace(path, spaces.Store(workspace.Default).Path)
		if err != nil {
			fatal(err)
		}
		if backup != "" {
			notice = "connections moved to workspaces/default · backup: " + filepath.Base(backup)
		}
	}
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
		if err := writeDefaultKeys(path); err != nil {
			fatal(err)
		}
		fmt.Printf("tql: key bindings written to %s (any [keys.*] there was replaced; the old file is %s.bak); edit them there\n", path, path)
		return
	}
	def, err := spaces.Load(workspace.Default)
	if err != nil {
		fatal(err)
	}
	saved := def.Connections(os.Getenv)
	tint, err := def.Tint()
	if err != nil {
		fatal(err)
	}
	if *inWorkspace != "" {
		if err := checkWorkspace(spaces, *inWorkspace); err != nil {
			fatal(err)
		}
	}
	// The workspace last on screen, unless one was asked for. One that has gone
	// since means default. Failing to write it down is not worth a complaint.
	start, remember := *inWorkspace, func(string) {}
	if statePath := state.DefaultPath(); statePath != "" {
		last := state.Load(statePath)
		if start == "" {
			start = last.Workspace
		}
		remember = func(name string) {
			if name != last.Workspace {
				last.Workspace = name
				_ = state.Save(statePath, last)
			}
		}
	}
	fileConns, err := connections(files, *format, *fakeRows, *fakeCols, *latency)
	if err != nil {
		fatal(err)
	}
	conns := append(saved, fileConns...) // saved connections first, as the sidebar lists them

	// The mouse reports far more motion than can be drawn; without this the hover
	// trails a quick pointer (see app.MotionThrottle).
	throttle := app.NewMotionThrottle(motionInterval)
	store := spaces.Store(workspace.Default)
	p := tea.NewProgram(
		app.New(app.Options{Connections: conns, PageSize: *pageSize, OpenFirst: true, Keymap: km, Format: cfg.Format.Command, Store: store, StorePath: store.Path, Notice: notice,
			Colour: tint, Protected: def.Protected, Workspaces: spaces, Workspace: start, Remember: remember, Queries: queries.Beside(path)}),
		tea.WithFilter(throttle.Filter),
	)
	throttle.Attach(p)
	if _, err := p.Run(); err != nil {
		fatal(err)
	}
}
