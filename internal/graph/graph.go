// Package graph holds the V2 graph-association wire contract shared by the CLI
// (internal/cmd) and the TUI action adapters: which source/target pairs are
// valid, where the association endpoint lives, and the bind/unbind body.
package graph

import (
	"fmt"
	"strings"
)

// SourceTypes lists the resource types usable as a graph source.
var SourceTypes = []string{"user", "device", "user_group", "device_group", "application"}

// TargetsBySource maps each source type to its allowed target types.
// Discovered via live JumpCloud V2 API probing — invalid combos return HTTP 400.
var TargetsBySource = map[string][]string{
	"user":         {"active_directory", "application", "g_suite", "idp_routing_policy", "ldap_server", "office_365", "password_manager_item", "radius_server", "system", "system_group"},
	"device":       {"command", "policy", "policy_group", "user", "user_group"},
	"user_group":   {"active_directory", "application", "g_suite", "idp_routing_policy", "ldap_server", "office_365", "password_manager_item", "radius_server", "system", "system_group"},
	"device_group": {"command", "policy", "policy_group", "user", "user_group"},
	"application":  {"user", "user_group"},
}

// TargetAlias maps user-friendly target names to the V2 API parameter value.
var TargetAlias = map[string]string{"device": "system", "device_group": "system_group"}

var prefixes = map[string]string{
	"user": "/users", "device": "/systems", "user_group": "/usergroups",
	"device_group": "/systemgroups", "application": "/applications",
}

// IsValidSource reports whether t is a graph source type.
func IsValidSource(t string) bool {
	for _, v := range SourceTypes {
		if t == v {
			return true
		}
	}
	return false
}

// APITarget resolves a target alias (device -> system) to the API value.
func APITarget(t string) string {
	if m, ok := TargetAlias[t]; ok {
		return m
	}
	return t
}

// IsValidTarget reports whether t (alias or API name) is valid for the source.
func IsValidTarget(source, t string) bool {
	for _, v := range TargetsBySource[source] {
		if APITarget(t) == v {
			return true
		}
	}
	return false
}

// TargetsFor lists the valid target types for a source, plus their aliases.
func TargetsFor(source string) []string {
	targets, ok := TargetsBySource[source]
	if !ok {
		return nil
	}
	out := append([]string(nil), targets...)
	for alias, name := range TargetAlias {
		for _, t := range targets {
			if t == name {
				out = append(out, alias)
				break
			}
		}
	}
	return out
}

// Prefix is the V2 endpoint prefix of a source type (e.g. "/users").
func Prefix(source string) (string, bool) { p, ok := prefixes[source]; return p, ok }

// ErrInvalidTarget is the shared validation message for an invalid pair.
func ErrInvalidTarget(source, target string) error {
	return fmt.Errorf("invalid target type %q for source %q. Valid targets for %s: %s",
		target, source, source, strings.Join(TargetsBySource[source], ", "))
}

// ManagePath is the association endpoint of one source object.
func ManagePath(source, sourceID string) string {
	return prefixes[source] + "/" + sourceID + "/associations"
}

// ManageBody is the bind (op "add") or unbind (op "remove") body.
func ManageBody(op, target, targetID string) map[string]any {
	return map[string]any{"op": op, "type": APITarget(target), "id": targetID}
}
