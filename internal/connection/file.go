package connection

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/fake"
	"github.com/yuuzanameu/tql/internal/source/memory"
)

// file is a CSV or JSON file. It is read the first time its objects are listed
// or opened, and kept afterwards; a failed read is not remembered, so fixing the
// file and retrying works.
type file struct {
	path, format string

	mu  sync.Mutex
	src *memory.Source
}

// File is a connection to one CSV or JSON file. format is "json", "csv" or ""
// to go by the extension. The file's single object has the file's name.
func File(path, format string) Connection { return &file{path: path, format: format} }

// Settings makes a file editable in the Connections view.
func (f *file) Settings() (path, format string) { return f.path, f.format }

func (f *file) Name() string { return filepath.Base(f.path) }
func (f *file) Kind() string { return KindFile }

func (f *file) load() (*memory.Source, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src != nil {
		return f.src, nil
	}
	src, err := memory.Open(f.path, f.format)
	if err != nil {
		return nil, f.plain(err)
	}
	f.src = src
	return src, nil
}

// plain drops the "path: " the memory adapter puts in front of a file's
// problems. The sidebar shows the error under the file's own row, in a narrow
// column, where the useful part is what comes after the path.
func (f *file) plain(err error) error {
	return errors.New(strings.TrimPrefix(err.Error(), f.path+": "))
}

func (f *file) Objects(context.Context) ([]Object, error) {
	src, err := f.load()
	if err != nil {
		return nil, err
	}
	return []Object{{Name: f.Name(), Count: src.Len()}}, nil
}

func (f *file) Open(_ context.Context, o Object) (source.Source, error) {
	if o.Name != f.Name() {
		return nil, fmt.Errorf("%s has no object %q", f.Name(), o.Name)
	}
	src, err := f.load()
	if err != nil {
		return nil, err // not `return f.load()`: that would wrap a nil *Source in a non-nil interface
	}
	return src, nil
}

// Generated is a development connection that serves rows made up on the fly:
// any number of them, with an artificial delay per request, for trying the
// paging and the sidebar against something big and slow.
func Generated(rows, cols int, latency time.Duration) Connection {
	s := fake.New(rows)
	s.Cols = cols
	s.Latency = latency
	return FromSource("generated rows", KindGenerated, rows, s)
}
