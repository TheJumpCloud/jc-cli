package tui

import "testing"

func TestVerifiedOrgName(t *testing.T) {
	multi := []byte(`{"results":[{"_id":"1","displayName":"First"},{"_id":"2","displayName":"Second"}]}`)
	for _, tc := range []struct {
		data     []byte
		id, want string
	}{
		{multi, "2", "Second"}, {multi, "", ""}, {multi, "3", ""},
		{[]byte(`{"results":[{"_id":"1","displayName":"First"}]}`), "", "First"},
		{[]byte(`{"_id":"1","displayName":"First"}`), "1", "First"},
		{[]byte(`garbage`), "", ""},
		{[]byte(`{"results":[{"_id":"1","displayName":"First"},{"_id":"1","displayName":"Other"}]}`), "1", ""},
	} {
		if got := verifiedOrgName(tc.data, tc.id); got != tc.want {
			t.Errorf("id %q got %q want %q", tc.id, got, tc.want)
		}
	}
}
