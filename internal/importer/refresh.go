package importer

import "enet-tools/internal/model"

// Refreshed is a subscription's nodes after a refresh.
type Refreshed struct {
	// Nodes are the subscription's nodes now, old ones keeping their IDs.
	Nodes []model.Node
	// Changed are the IDs of nodes matched by name alone: the airport
	// changed their address or credentials. Their ports keep forwarding to
	// them, which the user should be told.
	Changed []string
	// Removed are the IDs of nodes the subscription no longer serves. Their
	// mappings keep their ports and wait for another node.
	Removed []string
}

// Refresh matches what a subscription serves now (fresh, as Parse returns it)
// to its nodes before (old), so that a node keeps its ID, and so its ports,
// across refreshes:
//
//   - the same fingerprint is the same node, whatever its name now;
//   - otherwise the one unmatched old node of the same name is that node,
//     its parameters changed;
//   - otherwise it is a new node.
//
// Old nodes left unmatched are removed.
func Refresh(old, fresh []model.Node) Refreshed {
	var r Refreshed
	used := make([]bool, len(old))
	byPrint := map[string]int{}
	for i, n := range old {
		byPrint[n.Fingerprint] = i
	}
	pending := make([]bool, len(fresh))
	out := make([]model.Node, len(fresh))
	for j, n := range fresh {
		if i, ok := byPrint[n.Fingerprint]; ok && !used[i] {
			used[i] = true
			n.ID = old[i].ID
			out[j] = n
			continue
		}
		pending[j] = true
	}
	for j, n := range fresh {
		if !pending[j] {
			continue
		}
		if i := soleByName(old, used, n.Name); i >= 0 {
			used[i] = true
			n.ID = old[i].ID
			r.Changed = append(r.Changed, n.ID)
		} else {
			n.ID = NewID()
		}
		out[j] = n
	}
	for i, n := range old {
		if !used[i] {
			r.Removed = append(r.Removed, n.ID)
		}
	}
	r.Nodes = out
	return r
}

// soleByName is the index of the one unmatched old node named name, or -1
// when there is none or more than one (a name shared is no identity).
func soleByName(old []model.Node, used []bool, name string) int {
	found := -1
	for i, n := range old {
		if used[i] || n.Name != name {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}
