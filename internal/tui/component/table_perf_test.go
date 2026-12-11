package component

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func perfRows(n int) []json.RawMessage {
	pad := strings.Repeat("x", 900)
	rows := make([]json.RawMessage, n)
	for i := range rows {
		rows[i] = json.RawMessage(fmt.Sprintf(`{"name":"user%05d","n":%d,"pad":%q}`, (i*7919)%n, (i*31)%n, pad))
	}
	return rows
}

// BenchmarkTableViewLarge measures a repeat View of 10k ~1KB rows (the per-frame cost).
func BenchmarkTableViewLarge(b *testing.B) {
	t := &Table{Columns: []string{"name", "n"}, Rows: perfRows(10000), Width: 80, Height: 20}
	t.View()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.View()
	}
}

func BenchmarkTableSortRows10k(b *testing.B) {
	t := &Table{Specs: []Column{{Key: "name", Sort: SortText}, {Key: "n", Sort: SortNumber}}, Rows: perfRows(10000), Width: 80, Height: 20}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.SortRows([]string{"name", "n"}[i%2], i%3 == 0)
	}
}
