package logs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// File is a log file that starts over rather than grow past a size: the
// file becomes name.1, the one before it name.2, up to keep of them, and
// the oldest goes. A line is never split between two files.
//
// It is appended to, not written whole: unlike the data files (package
// store) it is no state the app reads back, and a crash costs it its last
// line at most. It is the user's alone to read: the log names the hosts
// their browsers go to.
//
// A File is for one goroutine at a time, as a Logger's outputs are.
type File struct {
	path string
	max  int64
	keep int
	f    *os.File
	size int64
}

// OpenFile opens the log file at path, to append to what it holds, and
// starts it over before a write would take it past max bytes, keeping the
// keep files before it.
func OpenFile(path string, max int64, keep int) (*File, error) {
	f := &File{path: path, max: max, keep: keep}
	if err := f.open(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *File) open() error {
	file, err := os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fi, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	f.f, f.size = file, fi.Size()
	return nil
}

// Write appends p, a whole line, to the file.
func (f *File) Write(p []byte) (int, error) {
	if f.f == nil {
		// It would not open after starting over: tried again each line.
		if err := f.open(); err != nil {
			return 0, err
		}
	}
	if f.size > 0 && f.size+int64(len(p)) > f.max {
		if err := f.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := f.f.Write(p)
	f.size += int64(n)
	return n, err
}

func (f *File) name(i int) string {
	if i == 0 {
		return f.path
	}
	return fmt.Sprintf("%s.%d", f.path, i)
}

// rotate moves each file one place on and opens a new one. A file that
// will not move (another program holds it open, on Windows) is emptied
// instead: the log loses its history rather than its bound.
func (f *File) rotate() error {
	// Closed first: Windows renames no open file.
	_ = f.f.Close()
	f.f = nil
	for i := f.keep; i >= 1; i-- {
		if err := os.Rename(f.name(i-1), f.name(i)); err != nil && !errors.Is(err, fs.ErrNotExist) && i == 1 {
			_ = os.Truncate(f.path, 0)
		}
	}
	if f.keep < 1 {
		_ = os.Truncate(f.path, 0)
	}
	return f.open()
}

// Close closes the file.
func (f *File) Close() error {
	if f.f == nil {
		return nil
	}
	err := f.f.Close()
	f.f = nil
	return err
}
