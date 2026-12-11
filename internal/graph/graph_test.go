package graph

import (
	"reflect"
	"testing"
)

func TestValidation(t *testing.T) {
	if !IsValidTarget("user", "device") || !IsValidTarget("user", "system") || IsValidTarget("application", "command") || IsValidTarget("nope", "user") {
		t.Fatal("target validation drifted")
	}
	for _, s := range SourceTypes {
		if _, ok := Prefix(s); !ok || !IsValidSource(s) {
			t.Fatalf("source %s has no prefix", s)
		}
	}
	if IsValidSource("policy") {
		t.Fatal("policy is not a source")
	}
}

func TestWire(t *testing.T) {
	if got := ManagePath("device_group", "abc"); got != "/systemgroups/abc/associations" {
		t.Fatal(got)
	}
	want := map[string]any{"op": "remove", "type": "system_group", "id": "x"}
	if got := ManageBody("remove", "device_group", "x"); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	if len(TargetsFor("application")) != 2 || TargetsFor("zzz") != nil {
		t.Fatal("TargetsFor")
	}
}
