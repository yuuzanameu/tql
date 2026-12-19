// Package queries keeps saved queries. They are plain files and nothing else: a
// pool is a folder, a query is a .sql file in it, and the names are the file
// names. There is no index and there are no ids, so renaming, editing or deleting
// by hand is all it takes.
//
//	~/.config/tql/queries/
//	└── default/
//	    ├── daily signups.sql
//	    └── temp.sql
//
// Workspaces name the pool they use, so that several can share one.
package queries

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// Default is the pool offered first.
	Default = "default"
	ext     = ".sql"
	maxName = 100     // runes
	maxSize = 1 << 20 // bytes: more than anyone types
)

// Dir is the folder the pools are in.
type Dir struct{ Path string }

// Beside is the pools' folder that goes with a settings file.
func Beside(configPath string) Dir {
	if configPath == "" {
		return Dir{}
	}
	return Dir{Path: filepath.Join(filepath.Dir(configPath), "queries")}
}

// CheckName says why a query or a pool cannot be called name, or nil.
func CheckName(name string) error {
	switch {
	case name == "":
		return errors.New("give it a name")
	case name != strings.TrimSpace(name):
		return errors.New("no spaces at the ends")
	case strings.ContainsAny(name, `/\`):
		return errors.New("a name cannot hold / or \\")
	case strings.HasPrefix(name, "."):
		return errors.New("a name cannot start with a dot")
	case strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name):
		return errors.New("that name has characters a file cannot show")
	case utf8.RuneCountInString(name) > maxName:
		return errors.New("that name is too long")
	}
	return nil
}

func (d Dir) pool(pool string) (string, error) {
	if d.Path == "" {
		return "", errors.New("there is nowhere to keep queries (no config location)")
	}
	if err := CheckName(pool); err != nil {
		return "", fmt.Errorf("query pool %q: %w", pool, err)
	}
	return filepath.Join(d.Path, pool), nil
}

func (d Dir) file(pool, name string) (string, error) {
	dir, err := d.pool(pool)
	if err != nil {
		return "", err
	}
	if err := CheckName(name); err != nil {
		return "", err
	}
	return filepath.Join(dir, name+ext), nil
}

// sorted orders names without regard to case.
func sorted(names []string) []string {
	sort.Slice(names, func(i, j int) bool {
		a, b := strings.ToLower(names[i]), strings.ToLower(names[j])
		return a < b || a == b && names[i] < names[j]
	})
	return names
}

func entries(dir string) ([]fs.DirEntry, error) {
	found, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return found, err
}

// Pools are the pools there are.
func (d Dir) Pools() ([]string, error) {
	if d.Path == "" {
		return nil, nil
	}
	found, err := entries(d.Path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range found {
		info, err := os.Stat(filepath.Join(d.Path, f.Name())) // follows a symlinked folder
		if err == nil && info.IsDir() && CheckName(f.Name()) == nil {
			out = append(out, f.Name())
		}
	}
	return sorted(out), nil
}

// List is the names of a pool's queries. A pool with no folder yet is empty.
func (d Dir) List(pool string) ([]string, error) {
	dir, err := d.pool(pool)
	if err != nil {
		return nil, err
	}
	found, err := entries(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range found {
		name, ok := strings.CutSuffix(f.Name(), ext)
		if ok && !f.IsDir() && CheckName(name) == nil {
			out = append(out, name)
		}
	}
	return sorted(out), nil
}

// Read is a query's text. The error of one that is not there is fs.ErrNotExist.
func (d Dir) Read(pool, name string) (string, error) {
	path, err := d.file(pool, name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	switch {
	case err != nil:
		return "", err
	case len(data) > maxSize:
		return "", fmt.Errorf("%s is too large to edit here", name)
	case !utf8.Valid(data):
		return "", fmt.Errorf("%s is not text", name)
	}
	return string(data), nil
}

// Create saves a new query and returns the name it got: the one asked for, or
// with a number after it if that is taken. It never writes over a file.
func (d Dir) Create(pool, name, text string) (string, error) {
	if _, err := d.file(pool, name); err != nil {
		return "", err
	}
	if err := Portable(name); err != nil {
		return "", err
	}
	dir, _ := d.pool(pool)
	// A query may hold passwords, so only its owner reads it.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	got := name
	for n := 2; ; n++ {
		f, err := os.OpenFile(filepath.Join(dir, got+ext), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) && n < 10000 {
			got = name + " " + strconv.Itoa(n)
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(text)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return got, err
	}
}

// Write replaces a query's text, whole or not at all.
func (d Dir) Write(pool, name, text string) error {
	path, err := d.file(pool, name)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // keep the link
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".save-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing left behind if it does not get there
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Chmod(mode)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Delete removes a query. One already gone is not an error.
func (d Dir) Delete(pool, name string) error {
	path, err := d.file(pool, name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Rename gives a query another name and returns the one it got: as with Create,
// a name that is taken gets a number, and no file is ever written over.
func (d Dir) Rename(pool, old, name string) (string, error) {
	from, err := d.file(pool, old)
	if err != nil {
		return "", err
	}
	if _, err := d.file(pool, name); err != nil {
		return "", err
	}
	if name == old {
		return old, nil
	}
	if err := Portable(name); err != nil {
		return "", err
	}
	had, err := os.Lstat(from)
	if err != nil {
		return "", err
	}
	// Where case is ignored (Windows, macOS), a change of case alone finds its own
	// file under the new name: that is not a name taken.
	if to, _ := d.file(pool, name); strings.EqualFold(old, name) {
		if found, err := os.Lstat(to); err == nil && os.SameFile(had, found) {
			return name, os.Rename(from, to)
		}
	}
	// Claim a free name with an empty file, then move the query onto it.
	got, err := d.Create(pool, name, "")
	if err != nil {
		return "", err
	}
	to, _ := d.file(pool, got)
	if err := os.Rename(from, to); err != nil {
		_ = os.Remove(to)
		return "", err
	}
	return got, nil
}
