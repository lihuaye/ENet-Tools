package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"enet-tools/internal/model"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Mappings written read back, and writing again keeps the version before as
// the backup.
func TestSaveKeepsBackup(t *testing.T) {
	s := open(t)
	first := []model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: "a", Listen: "127.0.0.1", Enabled: true}}
	second := append(first, model.Mapping{Port: 20002, Type: model.SOCKS5, NodeID: "b", Listen: "127.0.0.1"})
	if err := s.SaveMappings(first); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveMappings(second); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadMappings()
	if err != nil || len(got) != 2 || got[1].Port != 20002 {
		t.Fatalf("LoadMappings = %v, %v", got, err)
	}
	bak, err := read[[]model.Mapping](filepath.Join(s.Dir, mappingsFile+".bak"))
	if err != nil || len(bak) != 1 {
		t.Errorf("backup = %v, %v; want the first version", bak, err)
	}
}

// A file left unreadable, or gone between the two renames of a save cut
// short, reads from its backup instead.
func TestLoadFallsBackToBackup(t *testing.T) {
	s := open(t)
	want := []model.Mapping{{Port: 20001, NodeID: "a"}}
	if err := s.SaveMappings(want); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveMappings(append(want, model.Mapping{Port: 20002})); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Dir, mappingsFile)

	if err := os.WriteFile(path, []byte(`{"version":1,"data":[{"port":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadMappings(); err != nil || len(got) != 1 || got[0].Port != 20001 {
		t.Errorf("a torn file: %v, %v; want the backup", got, err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadMappings(); err != nil || len(got) != 1 {
		t.Errorf("a missing file: %v, %v; want the backup", got, err)
	}
}

// With no files yet, the settings are the defaults; an unreadable file with
// no backup is an error rather than silently empty data.
func TestLoadWithoutFiles(t *testing.T) {
	s := open(t)
	if got, err := s.LoadSettings(); err != nil || got != model.DefaultSettings() {
		t.Errorf("LoadSettings = %+v, %v; want the defaults", got, err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, nodesFile), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadNodes(); err == nil {
		t.Errorf("an unreadable nodes.json with no backup read as empty")
	}
}

// The files hold node passwords: only the user may read them.
func TestFilesArePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permission bits")
	}
	s := open(t)
	if err := s.SaveNodes(Nodes{Nodes: []model.Node{{ID: "a", Config: map[string]any{"password": "p"}}}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{s.Dir, filepath.Join(s.Dir, nodesFile)} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if perm := fi.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s is %v, readable by others", filepath.Base(p), perm)
		}
	}
}

// The time the app quit for an update is read once: taking it forgets it,
// its backup too, which load would otherwise fall back to at every start.
func TestTakeRelaunchForgets(t *testing.T) {
	s := open(t)
	first, second := time.Unix(1_000_000, 0), time.Unix(1_000_060, 0)
	for _, at := range []time.Time{first, second} { // the second keeps a .bak
		if err := s.SaveRelaunch(at); err != nil {
			t.Fatal(err)
		}
	}
	if at, err := s.TakeRelaunch(); err != nil || !at.Equal(second) {
		t.Fatalf("TakeRelaunch = %v, %v; want %v", at, err, second)
	}
	if at, err := s.TakeRelaunch(); err != nil || !at.IsZero() {
		t.Errorf("TakeRelaunch again = %v, %v; want the zero time", at, err)
	}
}
