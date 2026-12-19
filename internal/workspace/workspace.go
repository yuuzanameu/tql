// Package workspace keeps the named sets of connections. A workspace is a folder
// and nothing else: its name is the folder's name, and there are no ids, so
// renaming or deleting the folder by hand is all it takes to rename or delete the
// workspace. Inside, workspace.toml holds its connections and settings.
//
//	~/.config/tql/
//	├── config.toml              what applies everywhere: keys, the formatter
//	└── workspaces/
//	    ├── default/
//	    │   └── workspace.toml
//	    └── production/
//	        └── workspace.toml
//
// default is always there, with or without its folder.
package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yuuzanameu/tql/internal/config"
	"github.com/yuuzanameu/tql/internal/queries"
)

// Default is the name of the workspace there always is.
const Default = "default"

// File is the settings file inside a workspace's folder.
const File = "workspace.toml"

// Entry is one workspace folder. Info identifies the folder itself, so that one
// renamed while tql runs is recognised (os.SameFile).
type Entry struct {
	Name string
	Info os.FileInfo
}

// Dir is the folder the workspaces are in.
type Dir struct{ Path string }

// Beside is the workspaces folder that goes with a settings file.
func Beside(configPath string) Dir {
	if configPath == "" {
		return Dir{}
	}
	return Dir{Path: filepath.Join(filepath.Dir(configPath), "workspaces")}
}

// List is the workspaces there are besides default, by name. A folder is one
// whether or not it has a file yet; hidden folders are not.
func (d Dir) List() ([]Entry, error) {
	if d.Path == "" {
		return nil, nil
	}
	found, err := os.ReadDir(d.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, f := range found {
		name := f.Name()
		if strings.HasPrefix(name, ".") || strings.EqualFold(name, Default) {
			continue
		}
		info, err := os.Stat(filepath.Join(d.Path, name)) // follows a symlinked folder
		if err != nil || !info.IsDir() {
			continue
		}
		// Windows reads a folder's identity only when first compared, by its path,
		// which fails once it has been renamed: compare now, so that it is kept.
		os.SameFile(info, info)
		out = append(out, Entry{Name: name, Info: info})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// Store edits the named workspace's file.
func (d Dir) Store(name string) config.Store {
	return config.Store{Path: filepath.Join(d.Path, name, File)}
}

// Load reads the named workspace's file. A folder without one is an empty workspace.
func (d Dir) Load(name string) (config.Config, error) {
	path := d.Store(name).Path
	cfg, err := config.Load(path, false)
	if err != nil {
		return config.Config{}, err
	}
	if cfg.Keys != nil || cfg.Format.Command != nil {
		return config.Config{}, fmt.Errorf("%s: [keys] and [format] belong in config.toml, not in a workspace", path)
	}
	return cfg, nil
}

const template = `# A tql workspace. The folder's name is the workspace's name.
#
# colour = "red"      # red, orange, yellow, green, cyan, blue, violet, magenta or "#rrggbb"
# protected = true    # ask before a query that changes or removes data
# queries = "default" # the pool of saved queries; workspaces that name the same one share it
#
# [[connection]] tables go below.
`

// Check says why a name cannot be given to a new workspace, or nil.
func (d Dir) Check(name string) error {
	switch {
	case name == "":
		return errors.New("give it a name")
	case name != strings.TrimSpace(name):
		return errors.New("no spaces at the ends")
	case strings.ContainsAny(name, `/\`+"\x00"):
		return errors.New("a name cannot hold / or \\")
	case strings.HasPrefix(name, "."):
		return errors.New("a name cannot start with a dot")
	case strings.EqualFold(name, Default):
		return errors.New("that name is taken by the default workspace")
	}
	if err := queries.Portable(name); err != nil {
		return err
	}
	all, err := d.List()
	if err != nil {
		return err
	}
	for _, e := range all {
		if strings.EqualFold(e.Name, name) {
			return fmt.Errorf("there is already a workspace called %s", e.Name)
		}
	}
	return nil
}

// Create makes a new, empty workspace.
func (d Dir) Create(name string) error {
	if d.Path == "" {
		return errors.New("there is nowhere to keep workspaces (no home directory)")
	}
	if err := d.Check(name); err != nil {
		return err
	}
	if err := os.MkdirAll(d.Path, 0o700); err != nil {
		return err
	}
	dir := filepath.Join(d.Path, name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	// It may come to hold API keys and passwords, so only its owner reads it.
	return os.WriteFile(filepath.Join(dir, File), []byte(template), 0o600)
}

// Delete removes the named workspace's folder and everything in it. There is no
// getting it back. The default workspace cannot be removed.
func (d Dir) Delete(name string) error {
	all, err := d.List()
	if err != nil {
		return err
	}
	for _, e := range all { // only ever a folder that is listed as a workspace
		if e.Name == name {
			return os.RemoveAll(filepath.Join(d.Path, name)) // a symlink: the link alone
		}
	}
	return fmt.Errorf("there is no workspace called %s", name)
}
