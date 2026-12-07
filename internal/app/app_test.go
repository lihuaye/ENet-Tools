package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
)

// The window's view builds in both appearances, and every signal it reads it
// reads in a binding, so what it shows follows the state.
func TestViewBuilds(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := &app{settings: model.DefaultSettings()}
		tt := ui.NewTesterWith(a.view, 1180, 740, ui.TesterOptions{Dark: dark})
		tt.Frame()
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("dark %v: signals read outside any binding at %v", dark, u)
		}
		tt.Close()
	}
}
