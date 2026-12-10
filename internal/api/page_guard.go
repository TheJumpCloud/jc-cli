package api

import (
	"encoding/json"
	"sort"
)

// PageLoopError indicates that a pagination traversal cannot safely continue.
type PageLoopError struct{ Reason string }

func (e *PageLoopError) Error() string { return e.Reason }

// PageGuard tracks one traversal. Call Check once per page, in request order;
// start a new guard when the query changes. It is not safe for concurrent use.
type PageGuard struct {
	seen        map[string]struct{}
	previousIDs []string
}

// Check detects continuation cycles and consecutive pages containing the same
// IDs. Pages without IDs cannot be compared and reset the content guard.
func (g *PageGuard) Check(p *Page) error {
	if p.Next != "" {
		if _, ok := g.seen[p.Next]; ok {
			return &PageLoopError{Reason: "repeated pagination continuation"}
		}
	}
	ids := make([]string, 0, len(p.Rows))
	for _, row := range p.Rows {
		var obj map[string]json.RawMessage
		if json.Unmarshal(row, &obj) != nil {
			ids = nil
			break
		}
		id := obj["id"]
		if len(id) == 0 {
			id = obj["_id"]
		}
		if len(id) == 0 || string(id) == "null" || string(id) == `""` {
			ids = nil
			break
		}
		ids = append(ids, string(id))
	}
	sort.Strings(ids)
	if len(ids) > 0 && len(ids) == len(g.previousIDs) {
		equal := true
		for i := range ids {
			if ids[i] != g.previousIDs[i] {
				equal = false
				break
			}
		}
		if equal {
			return &PageLoopError{Reason: "repeated pagination page IDs"}
		}
	}
	g.previousIDs = ids
	if p.Next != "" {
		if g.seen == nil {
			g.seen = make(map[string]struct{})
		}
		g.seen[p.Next] = struct{}{}
	}
	return nil
}
