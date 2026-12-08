// Package store keeps the app's data in JSON files in one directory:
// settings.json, nodes.json (subscriptions and nodes) and mappings.json,
// and for the next start alone relaunch.json, when the app quit to start
// again updated.
//
// A file is written whole to a temporary file, synced, and renamed over the
// old one, which is kept as name.bak first: a crash leaves the old file or
// the new one, never half of one. Reading falls back to the .bak when the
// file is missing or unreadable.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"enet-tools/internal/model"
)

// version is the files' format; a later format reads earlier ones and
// migrates them.
const version = 1

const (
	settingsFile = "settings.json"
	nodesFile    = "nodes.json"
	mappingsFile = "mappings.json"
	relaunchFile = "relaunch.json"
)

// Store is the app's data directory.
type Store struct{ Dir string }

// Open makes dir if it is missing, readable by the user alone: node
// passwords and UUIDs are in it, in the clear.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{Dir: dir}, nil
}

// Nodes is nodes.json: the subscriptions and every node, theirs and those
// added on their own.
type Nodes struct {
	Subscriptions []model.Subscription `json:"subscriptions"`
	Nodes         []model.Node         `json:"nodes"`
}

type envelope[T any] struct {
	Version int `json:"version"`
	Data    T   `json:"data"`
}

// LoadSettings reads the settings, the defaults when there are none yet.
func (s *Store) LoadSettings() (model.Settings, error) {
	return load(s, settingsFile, model.DefaultSettings())
}

// SaveSettings writes the settings.
func (s *Store) SaveSettings(v model.Settings) error { return save(s, settingsFile, v) }

// LoadNodes reads the subscriptions and nodes, none when there are none yet.
func (s *Store) LoadNodes() (Nodes, error) { return load(s, nodesFile, Nodes{}) }

// SaveNodes writes the subscriptions and nodes.
func (s *Store) SaveNodes(v Nodes) error { return save(s, nodesFile, v) }

// LoadMappings reads the mappings, none when there are none yet.
func (s *Store) LoadMappings() ([]model.Mapping, error) {
	return load(s, mappingsFile, []model.Mapping(nil))
}

// SaveMappings writes the mappings.
func (s *Store) SaveMappings(v []model.Mapping) error { return save(s, mappingsFile, v) }

// SaveRelaunch records that the app quits at at to start again as a new
// version.
func (s *Store) SaveRelaunch(at time.Time) error { return save(s, relaunchFile, at) }

// TakeRelaunch returns when the app last quit to start again updated, the
// zero time if it did not, and forgets it, backup included: it is for the
// start that follows alone.
func (s *Store) TakeRelaunch() (time.Time, error) {
	at, err := load(s, relaunchFile, time.Time{})
	path := filepath.Join(s.Dir, relaunchFile)
	for _, p := range []string{path, path + ".bak"} {
		if rerr := os.Remove(p); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) && err == nil {
			err = rerr
		}
	}
	return at, err
}

// load reads name, else its .bak, else gives def. It fails only when a file
// is there and neither it nor its backup reads.
func load[T any](s *Store, name string, def T) (T, error) {
	path := filepath.Join(s.Dir, name)
	v, err := read[T](path)
	if err == nil {
		return v, nil
	}
	missing := errors.Is(err, fs.ErrNotExist)
	if bv, berr := read[T](path + ".bak"); berr == nil {
		return bv, nil
	} else if missing && errors.Is(berr, fs.ErrNotExist) {
		return def, nil
	}
	return def, fmt.Errorf("读取 %s 失败：%w", name, err)
}

func read[T any](path string) (T, error) {
	var env envelope[T]
	b, err := os.ReadFile(path)
	if err != nil {
		return env.Data, err
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return env.Data, err
	}
	if env.Version > version {
		return env.Data, fmt.Errorf("文件格式版本 %d 比本程序新", env.Version)
	}
	return env.Data, nil
}

// save writes v to name: to a temporary file first, synced, then the old
// file becomes name.bak and the new one takes its name.
func save[T any](s *Store, name string, v T) error {
	b, err := json.MarshalIndent(envelope[T]{Version: version, Data: v}, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.Dir, name)
	tmp, err := os.CreateTemp(s.Dir, name+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone already once renamed
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(path, path+".bak"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
