package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/spf13/viper"
)

// TUI pins are stored under "tui.pins" as an ordered list. The legacy
// "tui.bookmarks" string list is read when "tui.pins" is absent (migration
// happens in memory, on read) and is never rewritten or deleted afterwards, so
// a failed save or a downgrade still finds the original keys.
//
// Schema (YAML):
//
//	tui:
//	  bookmarks: [users, devices]        # legacy, left untouched
//	  pins:
//	    - {id: "resource:users", kind: resource, resource: users}
//	    - id: "object:users:5f1c"
//	      kind: object
//	      resource: users
//	      object_id: 5f1c
//	      label: jdoe
//	      scope: {profile: prod, org_id: o1, region: us}
//	    - id: "query:devices:3fa9c2d41b7e"
//	      kind: query
//	      resource: devices
//	      label: Stale Macs
//	      filters: [{field: os, op: eq, value: macOS}]
//	      sort: -lastContact
//	      scope: {profile: prod, org_id: o1, region: us}
const pinsKey = "tui.pins"

// PinKind is the type of a pin.
type PinKind string

const (
	PinResource PinKind = "resource" // a resource list, global to all scopes
	PinObject   PinKind = "object"   // one object (ID + display label), scoped
	PinQuery    PinKind = "query"    // a saved filter/sort/search, scoped
)

// PinScope is the effective session a scoped pin belongs to. A pin is only
// ever returned to, and only ever modified by, its own scope.
type PinScope struct {
	Profile string `mapstructure:"profile"`
	OrgID   string `mapstructure:"org_id"` // may be empty for profiles without an org
	Region  string `mapstructure:"region"`
}

// PinFilter is one serializable filter clause (same operators as internal/filter).
type PinFilter struct {
	Field string `mapstructure:"field"`
	Op    string `mapstructure:"op"`
	Value string `mapstructure:"value"`
}

// Pin is one ordered pin. Build with ResourcePin/ObjectPin/QueryPin so ID is
// the stable identity; Validate rejects an ID that does not match the content.
type Pin struct {
	ID       string      `mapstructure:"id"`
	Kind     PinKind     `mapstructure:"kind"`
	Resource string      `mapstructure:"resource"`
	ObjectID string      `mapstructure:"object_id"`
	Label    string      `mapstructure:"label"`
	Search   string      `mapstructure:"search"`
	Filters  []PinFilter `mapstructure:"filters"`
	Sort     string      `mapstructure:"sort"` // "field" or "-field" (descending)
	Scope    PinScope    `mapstructure:"scope"`

	// extra holds top-level fields this build does not know (written by a
	// newer jc or by hand). loadAllPins fills it and toMap writes it back, so a
	// rewrite does not drop them. Unknown fields nested inside scope or
	// filters are not preserved.
	extra map[string]any
}

var pinKnownFields = map[string]bool{"id": true, "kind": true, "resource": true, "object_id": true,
	"label": true, "search": true, "sort": true, "filters": true, "scope": true}

// ResourcePin pins a resource list by registry key.
func ResourcePin(resource string) Pin {
	return Pin{ID: "resource:" + resource, Kind: PinResource, Resource: resource}
}

// ObjectPin pins one object. Identity is resource+object ID; the label is
// display-only, so renaming an object does not create a second pin.
func ObjectPin(scope PinScope, resource, objectID, label string) Pin {
	return Pin{ID: "object:" + resource + ":" + objectID, Kind: PinObject,
		Resource: resource, ObjectID: objectID, Label: label, Scope: scope}
}

// QueryPin pins a search/filter/sort. Identity is a hash of the query, so
// saving the same query twice is one pin; the label is display-only.
func QueryPin(scope PinScope, resource, label, search string, filters []PinFilter, sort string) Pin {
	p := Pin{Kind: PinQuery, Resource: resource, Label: label, Search: search,
		Filters: filters, Sort: sort, Scope: scope}
	p.ID = p.wantID()
	return p
}

func (p Pin) wantID() string {
	switch p.Kind {
	case PinResource:
		return "resource:" + p.Resource
	case PinObject:
		return "object:" + p.Resource + ":" + p.ObjectID
	}
	h := sha256.New()
	for _, s := range []string{p.Resource, p.Search, p.Sort} {
		fmt.Fprintf(h, "%d:%s|", len(s), s)
	}
	for _, f := range p.Filters {
		fmt.Fprintf(h, "%d:%s|%d:%s|%d:%s|", len(f.Field), f.Field, len(f.Op), f.Op, len(f.Value), f.Value)
	}
	return "query:" + p.Resource + ":" + hex.EncodeToString(h.Sum(nil))[:12]
}

var (
	pinOps          = map[string]bool{"eq": true, "ne": true, "gt": true, "gte": true, "lt": true, "lte": true}
	credentialWords = []string{"password", "secret", "token", "apikey", "api_key", "credential", "private_key", "privatekey"}
)

func noControl(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) })
}

func validResourceKey(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

func validFieldName(s string) error {
	if !validResourceKey(s) {
		return fmt.Errorf("invalid field name %q", s)
	}
	l := strings.ToLower(s)
	for _, w := range credentialWords {
		if strings.Contains(l, w) {
			return fmt.Errorf("field %q looks like a credential and cannot be pinned", s)
		}
	}
	return nil
}

// Validate reports whether the scope can own pins.
func (s PinScope) Validate() error {
	if s.Profile == "" || s.Region == "" {
		return errors.New("pin scope needs a profile and a region")
	}
	for _, v := range []string{s.Profile, s.OrgID, s.Region} {
		if !noControl(v) {
			return errors.New("pin scope contains control characters")
		}
	}
	return nil
}

// Validate checks the pin is well formed, credential-free and self-consistent.
func (p Pin) Validate() error {
	if !validResourceKey(p.Resource) {
		return fmt.Errorf("pin %q: invalid resource key %q", p.ID, p.Resource)
	}
	if !noControl(p.Label) || len(p.Label) > 200 {
		return fmt.Errorf("pin %q: invalid label", p.ID)
	}
	switch p.Kind {
	case PinResource:
		if p.ObjectID != "" || p.Label != "" || p.Search != "" || p.Sort != "" || len(p.Filters) > 0 || p.Scope != (PinScope{}) {
			return fmt.Errorf("pin %q: a resource pin carries only a resource key", p.ID)
		}
	case PinObject:
		if p.ObjectID == "" || len(p.ObjectID) > 256 || !noControl(p.ObjectID) {
			return fmt.Errorf("pin %q: invalid object id", p.ID)
		}
		if p.Search != "" || p.Sort != "" || len(p.Filters) > 0 {
			return fmt.Errorf("pin %q: an object pin carries no query", p.ID)
		}
		if err := p.Scope.Validate(); err != nil {
			return fmt.Errorf("pin %q: %w", p.ID, err)
		}
	case PinQuery:
		if p.Label == "" {
			return fmt.Errorf("pin %q: a query pin needs a label", p.ID)
		}
		if p.ObjectID != "" {
			return fmt.Errorf("pin %q: a query pin has no object id", p.ID)
		}
		if p.Search == "" && p.Sort == "" && len(p.Filters) == 0 {
			return fmt.Errorf("pin %q: empty query", p.ID)
		}
		if len(p.Search) > 512 || !noControl(p.Search) {
			return fmt.Errorf("pin %q: invalid search", p.ID)
		}
		if p.Sort != "" {
			if err := validFieldName(strings.TrimPrefix(p.Sort, "-")); err != nil {
				return fmt.Errorf("pin %q: sort: %w", p.ID, err)
			}
		}
		for _, f := range p.Filters {
			if err := validFieldName(f.Field); err != nil {
				return fmt.Errorf("pin %q: filter: %w", p.ID, err)
			}
			if !pinOps[f.Op] {
				return fmt.Errorf("pin %q: filter operator %q not one of eq ne gt gte lt lte", p.ID, f.Op)
			}
			if len(f.Value) > 512 || !noControl(f.Value) {
				return fmt.Errorf("pin %q: invalid filter value", p.ID)
			}
		}
		if err := p.Scope.Validate(); err != nil {
			return fmt.Errorf("pin %q: %w", p.ID, err)
		}
	default:
		return fmt.Errorf("pin %q: unknown kind %q", p.ID, p.Kind)
	}
	if p.ID != p.wantID() {
		return fmt.Errorf("pin %q: id does not match content (want %q)", p.ID, p.wantID())
	}
	return nil
}

func (p Pin) visibleTo(s PinScope) bool { return p.Kind == PinResource || p.Scope == s }

func (p Pin) toMap() map[string]any {
	m := map[string]any{}
	for k, v := range p.extra {
		m[k] = v
	}
	m["id"], m["kind"], m["resource"] = p.ID, string(p.Kind), p.Resource
	set := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	set("object_id", p.ObjectID)
	set("label", p.Label)
	set("search", p.Search)
	set("sort", p.Sort)
	if len(p.Filters) > 0 {
		fs := make([]map[string]any, len(p.Filters))
		for i, f := range p.Filters {
			fs[i] = map[string]any{"field": f.Field, "op": f.Op, "value": f.Value}
		}
		m["filters"] = fs
	}
	if p.Kind != PinResource {
		m["scope"] = map[string]any{"profile": p.Scope.Profile, "org_id": p.Scope.OrgID, "region": p.Scope.Region}
	}
	return m
}

// loadAllPins returns every stored pin across all scopes, in stored order,
// deduplicated by (scope, ID). Read-only: legacy bookmarks are migrated in
// memory. Any malformed entry fails the whole load, so a save can never drop
// data it could not read.
func loadAllPins() ([]Pin, error) {
	var pins []Pin
	if viper.IsSet(pinsKey) {
		if err := viper.UnmarshalKey(pinsKey, &pins); err != nil {
			return nil, fmt.Errorf("invalid %s in config: %w", pinsKey, err)
		}
		for _, p := range pins {
			if err := p.Validate(); err != nil {
				return nil, fmt.Errorf("invalid %s in config: %w", pinsKey, err)
			}
		}
		if raw, _ := viper.Get(pinsKey).([]any); len(raw) == len(pins) {
			for i, r := range raw {
				m, _ := r.(map[string]any)
				for k, v := range m {
					if !pinKnownFields[strings.ToLower(k)] {
						if pins[i].extra == nil {
							pins[i].extra = map[string]any{}
						}
						pins[i].extra[k] = v
					}
				}
			}
		}
	} else {
		for _, k := range viper.GetStringSlice("tui.bookmarks") {
			if k = strings.TrimSpace(k); validResourceKey(k) {
				pins = append(pins, ResourcePin(k))
			}
		}
	}
	type id struct {
		s  PinScope
		id string
	}
	seen := map[id]bool{}
	out := pins[:0]
	for _, p := range pins {
		if k := (id{p.Scope, p.ID}); !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out, nil
}

// LoadPins returns the ordered pins visible to scope: all resource pins plus
// the object/query pins stored for exactly this profile+org+region. The zero
// scope returns resource pins only.
func LoadPins(scope PinScope) ([]Pin, error) {
	if scope != (PinScope{}) {
		if err := scope.Validate(); err != nil {
			return nil, err
		}
	}
	all, err := loadAllPins()
	if err != nil {
		return nil, err
	}
	var out []Pin
	for _, p := range all {
		if p.visibleTo(scope) {
			out = append(out, p)
		}
	}
	return out, nil
}

// SavePins replaces the pins visible to scope with pins (in the given order).
// Pins of other scopes are kept untouched. Nothing is written if validation
// fails, the stored pins or the file on disk are unreadable, or the file is
// read-only; the write itself is temp file + rename (0600), so the original
// survives any failure, and the in-memory value is restored on error.
func SavePins(scope PinScope, pins []Pin) error {
	if scope != (PinScope{}) {
		if err := scope.Validate(); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, p := range pins {
		if err := p.Validate(); err != nil {
			return err
		}
		if !p.visibleTo(scope) {
			return fmt.Errorf("pin %q does not belong to the current scope", p.ID)
		}
		if seen[p.ID] {
			return fmt.Errorf("duplicate pin %q", p.ID)
		}
		seen[p.ID] = true
	}
	all, err := loadAllPins()
	if err != nil {
		return err
	}
	next := append([]Pin(nil), pins...)
	stored := map[string]Pin{}
	for _, p := range all {
		if p.visibleTo(scope) {
			stored[p.ID] = p
		}
	}
	for i, p := range next {
		if p.extra == nil { // rebuilt pin: keep the unknown fields of the stored one
			next[i].extra = stored[p.ID].extra
		}
	}
	for _, p := range all {
		if !p.visibleTo(scope) {
			next = append(next, p) // other sessions' pins survive, after ours
		}
	}
	return writePins(next)
}

// writePins persists the complete stored list (all scopes). Only tui.pins is
// recorded for saving; flags and env in viper never reach the file.
func writePins(next []Pin) error {
	for _, p := range next {
		if err := p.Validate(); err != nil {
			return err
		}
	}
	if err := checkConfigWritable(); err != nil {
		return err
	}
	maps := make([]any, len(next)) // []any, the shape viper reads back from YAML
	for i, p := range next {
		maps[i] = p.toMap()
	}

	prev, wasSet := viper.Get(pinsKey), viper.IsSet(pinsKey)
	if err := PersistSet(pinsKey, maps); err != nil {
		if wasSet {
			viper.Set(pinsKey, prev)
		} else {
			viper.Set(pinsKey, nil)
		}
		return err
	}
	return nil
}

// checkConfigWritable refuses to overwrite a file that is read-only or that no
// longer parses (it may have been edited since Init; replacing it would lose
// whatever the user wrote).
func checkConfigWritable() error {
	path := ConfigPath()
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot save pins: %w", err)
	}
	if fi.Mode().Perm()&0200 == 0 {
		return fmt.Errorf("cannot save pins: %s is read-only", path)
	}
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		return fmt.Errorf("cannot save pins: config file %s is not readable: %w", path, err)
	}
	return nil
}

// LegacyBookmarkWarnings lists legacy tui.bookmarks entries that cannot become
// pins (invalid resource key) while tui.pins does not exist yet. They are
// skipped, not deleted: tui.bookmarks is never rewritten. The TUI and
// "jc doctor" show these so the skip is not silent.
func LegacyBookmarkWarnings() []string {
	if viper.IsSet(pinsKey) {
		return nil
	}
	var bad []string
	for _, k := range viper.GetStringSlice("tui.bookmarks") {
		if k = strings.TrimSpace(k); k != "" && !validResourceKey(k) {
			bad = append(bad, fmt.Sprintf("tui.bookmarks entry %q is not a valid resource key and was not migrated to pins", k))
		}
	}
	return bad
}
