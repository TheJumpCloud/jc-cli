package screen

import (
	"reflect"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

func fx(field, op, value string) filter.Expression {
	return filter.Expression{Field: field, Operator: op, Value: value}
}

type dqCase struct {
	name    string
	search  string
	filters []filter.Expression
	sort    string
}

// dqCases covers every chip kind, combinations, and the characters that are
// operators or separators in the chip syntax.
func dqCases() []dqCase {
	cases := []dqCase{
		{name: "search only", search: "alice"},
		{name: "search with spaces", search: "alice smith"},
		{name: "one eq", filters: []filter.Expression{fx("department", "eq", "Eng")}},
		{name: "two chips", filters: []filter.Expression{fx("department", "eq", "Eng"), fx("email", "eq", "a@x.io")}},
		{name: "two chips and search", search: "bob", filters: []filter.Expression{fx("department", "eq", "Eng"), fx("email", "ne", "a@x.io")}},
		{name: "three chips sorted", filters: []filter.Expression{fx("department", "eq", "Eng"), fx("email", "ne", "a"), fx("username", "gte", "m")}, sort: "-username"},
		{name: "sort only", sort: "username"},
		{name: "search and sort", search: "x", sort: "-email"},
		{name: "same field twice", filters: []filter.Expression{fx("username", "gt", "a"), fx("username", "lt", "m")}},
	}
	for _, op := range []string{"eq", "ne", "gt", "gte", "lt", "lte"} {
		cases = append(cases, dqCase{name: "op " + op, filters: []filter.Expression{fx("department", op, "Eng")}})
	}
	for _, v := range []string{
		"a=b", "a<b", "a>b", "a!b", "a:b", "a~b", "a!=b", "a>=b", "a<=b", "=", "<", ">", "!", ":", "~",
		"=x", "<x", ">x", "!x", ":x", "~x", "x=", "x:", "x~", "eq:x", "ne:y", "like:z", "a=b<c>!d",
		`http://h:80/p?q=1&r<2>3!4~5`, `DOMAIN\user`, `C:\new\table`, `a\\b`, `trailing\`, "two  spaces", "日本語", "x'\"y",
	} {
		for _, op := range []string{"eq", "gte"} {
			cases = append(cases,
				dqCase{name: "value " + op + " " + v, filters: []filter.Expression{fx("department", op, v)}},
				dqCase{name: "value with other chips " + op + " " + v, search: "s", filters: []filter.Expression{fx("email", "eq", "q"), fx("department", op, v), fx("username", "ne", v)}, sort: "-username"},
			)
		}
		cases = append(cases, dqCase{name: "search " + v, search: v}, dqCase{name: "search and filter " + v, search: v, filters: []filter.Expression{fx("department", "eq", v)}})
	}
	return cases
}

func dqList(t *testing.T, c dqCase) *ListScreen {
	t.Helper()
	l := NewListScreen(uxEntry(t, "users"))
	l.filterBar.SetQuery(c.search, c.filters)
	if c.sort != "" {
		l.table.SortField, l.table.SortDesc = strings.TrimPrefix(c.sort, "-"), strings.HasPrefix(c.sort, "-")
	}
	return l
}

func dqSame(t *testing.T, what string, l *ListScreen, c dqCase) {
	t.Helper()
	if l.destErr != "" {
		t.Fatalf("%s: list refused the query: %s", what, l.destErr)
	}
	if l.filterBar.SearchTerm() != c.search || !reflect.DeepEqual(append([]filter.Expression(nil), l.filterBar.Filters()...), append([]filter.Expression(nil), c.filters...)) || l.sortString() != c.sort {
		t.Fatalf("%s: got search=%q filters=%v sort=%q, want search=%q filters=%v sort=%q",
			what, l.filterBar.SearchTerm(), l.filterBar.Filters(), l.sortString(), c.search, c.filters, c.sort)
	}
}

func dqOpen(t *testing.T, r *DestinationResolver, d session.Destination) *ListScreen {
	t.Helper()
	msg, ok := r.OpenSession(d)().(tui.PushScreenMsg)
	if !ok {
		t.Fatalf("OpenSession(%+v) did not push a screen", d)
	}
	l, ok := msg.Screen.(*ListScreen)
	if !ok {
		t.Fatalf("pushed %T", msg.Screen)
	}
	return l
}

// list -> Destination -> OpenSession -> list, for every chip kind and combination.
func TestDestinationQueryListRoundTrip(t *testing.T) {
	r := NewDestinationResolver(tui.BuildRegistry())
	for _, c := range dqCases() {
		t.Run(c.name, func(t *testing.T) {
			l1 := dqList(t, c)
			d1 := l1.Destination()
			if strings.Count(d1.Query, "\n") != len(c.filters)+btoi(c.search != "")-1 && (len(c.filters) > 0 || c.search != "") {
				t.Fatalf("one chip per line expected: %q", d1.Query)
			}
			l2 := dqOpen(t, r, d1)
			dqSame(t, "reopened", l2, c)
			if d2 := l2.Destination(); d2 != d1 {
				t.Fatalf("destination changed on reopen: %+v != %+v", d2, d1)
			}
			// FromSession canonicalises without changing a canonical query.
			if fs, err := FromSession(d1); err != nil || fs.Query != d1.Query || fs.Sort != d1.Sort {
				t.Fatalf("FromSession: %+v %v", fs, err)
			}
		})
	}
}

// list -> Destination -> pin -> reopen.
func TestDestinationQueryPinRoundTrip(t *testing.T) {
	r := NewDestinationResolver(tui.BuildRegistry())
	scope := config.PinScope{Profile: "prod", OrgID: "org-1", Region: "us"}
	for _, c := range dqCases() {
		if c.search == "" && len(c.filters) == 0 && c.sort == "" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			d1 := dqList(t, c).Destination()
			pin, err := Destination{Destination: d1, Label: "saved"}.Pin(scope)
			if err != nil {
				t.Fatalf("pin: %v", err)
			}
			if pin.Search != c.search || len(pin.Filters) != len(c.filters) || pin.Sort != c.sort {
				t.Fatalf("pin content %+v", pin)
			}
			for i, f := range c.filters {
				if pin.Filters[i] != (config.PinFilter{Field: f.Field, Op: f.Operator, Value: f.Value}) {
					t.Fatalf("pin filter %d: %+v", i, pin.Filters[i])
				}
			}
			if err := pin.Validate(); err != nil {
				t.Fatal(err)
			}
			back := PinDestination(pin)
			if back.Destination != d1 || back.Label != "saved" {
				t.Fatalf("pin destination %+v != %+v", back.Destination, d1)
			}
			l2 := dqOpen(t, r, back.Destination)
			dqSame(t, "reopened from pin", l2, c)
			l3, ok := r.Open(back)().(tui.PushScreenMsg)
			if !ok {
				t.Fatal("resolver did not open the pin destination")
			}
			dqSame(t, "opened via Open", l3.Screen.(*ListScreen), c)
			// pin -> destination -> pin is the identity
			again, err := back.Pin(scope)
			if err != nil || again.ID != pin.ID {
				t.Fatalf("pin identity changed: %v %v", again.ID, err)
			}
		})
	}
}

// Newlines (and other control characters) never split a chip or silently
// change a query: the text stays one chip per line and is refused as a whole.
func TestDestinationQueryNewlinesAreRefusedNotSplit(t *testing.T) {
	r := NewDestinationResolver(tui.BuildRegistry())
	scope := config.PinScope{Profile: "prod", OrgID: "org-1", Region: "us"}
	for name, c := range map[string]dqCase{
		"value":       {filters: []filter.Expression{fx("department", "eq", "a\nb")}},
		"value crlf":  {filters: []filter.Expression{fx("department", "eq", "a\r\nb")}},
		"edge":        {filters: []filter.Expression{fx("department", "eq", "x\n")}},
		"search":      {search: "a\nb"},
		"with others": {search: "s", filters: []filter.Expression{fx("email", "eq", "q"), fx("department", "ne", "p\nq:eq:z")}},
		"tab":         {filters: []filter.Expression{fx("department", "eq", "a\tb")}},
		"escape":      {filters: []filter.Expression{fx("department", "eq", "a\x1b[2Jb")}},
	} {
		t.Run(name, func(t *testing.T) {
			d := dqList(t, c).Destination()
			if lines := strings.Split(d.Query, "\n"); len(lines) != len(c.filters)+btoi(c.search != "") {
				t.Fatalf("a newline leaked into the chip text: %q", d.Query)
			}
			if _, err := FromSession(d); err == nil || !strings.Contains(err.Error(), "control character") {
				t.Fatalf("FromSession: %v", err)
			}
			if f, ok := r.OpenSession(d)().(tui.FlashMsg); !ok || f.Severity == 0 {
				t.Fatalf("OpenSession did not refuse: %#v", f)
			}
			dest := Destination{Destination: d, Label: "x"}
			if err := dest.Validate(); err == nil {
				t.Fatal("Validate accepted it")
			}
			if _, err := dest.Pin(scope); err == nil {
				t.Fatal("Pin accepted it")
			}
			if l := NewListScreenForDestination(uxEntry(t, "users"), d); l.destErr == "" || l.filterBar.SearchTerm() != "" || len(l.filterBar.Filters()) != 0 {
				t.Fatalf("list applied a refused query: err=%q", l.destErr)
			}
		})
	}
	// A hand-written two-chip query is two chips, with LF or CRLF between them.
	for _, q := range []string{"department:eq:Eng\nemail:eq:a@x.io", "department:eq:Eng\r\nemail:eq:a@x.io\r\n", "\n department:eq:Eng \n\n email=a@x.io\n"} {
		l := dqOpen(t, r, session.Destination{Resource: "users", Query: q})
		dqSame(t, "hand-written", l, dqCase{filters: []filter.Expression{fx("department", "eq", "Eng"), fx("email", "eq", "a@x.io")}})
	}
}

// R4's probe: a two-chip query built by a list opens through the session path.
func TestR4DestinationRoundTrip(t *testing.T) {
	entry := uxEntry(t, "users")
	r := NewDestinationResolver(tui.BuildRegistry())
	for _, q := range []string{"department:eq:Eng", "department:eq:Eng\n~bob", "~bob", "department:eq:Eng\nemail:eq:a@x.io", "department=Eng"} {
		l := NewListScreenForDestination(entry, session.Destination{Resource: "users", Query: q, Sort: "-username"})
		if l.destErr != "" {
			t.Fatalf("%q: %s", q, l.destErr)
		}
		dst := l.Destination()
		if _, err := FromSession(dst); err != nil {
			t.Fatalf("%q: FromSession(%q): %v", q, dst.Query, err)
		}
		l2 := dqOpen(t, r, dst)
		if l2.destErr != "" || l2.Destination() != dst {
			t.Fatalf("%q: reopened as %+v (err %q), want %+v", q, l2.Destination(), l2.destErr, dst)
		}
	}
}

func TestParseDestinationQuery(t *testing.T) {
	type want struct {
		search  string
		filters []filter.Expression
	}
	for q, w := range map[string]want{
		"":                                    {},
		"\n\n":                                {},
		"~alice":                              {search: "alice"},
		"  ~  alice  ":                        {search: "alice"},
		"alice":                               {search: "alice"},
		"os:eq:macOS":                         {filters: []filter.Expression{fx("os", "eq", "macOS")}},
		"address.city:eq:Oslo":                {filters: []filter.Expression{fx("address.city", "eq", "Oslo")}},
		"os:macOS":                            {filters: []filter.Expression{fx("os", "eq", "macOS")}},
		"os=macOS":                            {filters: []filter.Expression{fx("os", "eq", "macOS")}},
		"os!=macOS":                           {filters: []filter.Expression{fx("os", "ne", "macOS")}},
		"a:gte:1\nb:lt:2\n~x":                 {search: "x", filters: []filter.Expression{fx("a", "gte", "1"), fx("b", "lt", "2")}},
		`path:eq:C:\\dir`:                     {filters: []filter.Expression{fx("path", "eq", `C:\dir`)}},
		`path:eq:C:\dir`:                      {filters: []filter.Expression{fx("path", "eq", `C:\dir`)}},
		"url:eq:http://x:80/a=b":              {filters: []filter.Expression{fx("url", "eq", "http://x:80/a=b")}},
		"~a:b=c<d>e!f~g":                      {search: "a:b=c<d>e!f~g"},
		"~~tilde":                             {search: "~tilde"},
		"department:eq:  padded  ":            {filters: []filter.Expression{fx("department", "eq", "padded")}},
		"department:eq:a\\\\nb":               {filters: []filter.Expression{fx("department", "eq", `a\nb`)}},
		"x:eq:1\n~two words\n":                {search: "two words", filters: []filter.Expression{fx("x", "eq", "1")}},
		"department:eq:Eng\r\n~bob\r\n":       {search: "bob", filters: []filter.Expression{fx("department", "eq", "Eng")}},
		"department:eq:a:eq:b":                {filters: []filter.Expression{fx("department", "eq", "a:eq:b")}},
		"department:eq:~":                     {filters: []filter.Expression{fx("department", "eq", "~")}},
		"department:eq:a\\":                   {filters: []filter.Expression{fx("department", "eq", "a\\")}},
		"department:eq:\\q":                   {filters: []filter.Expression{fx("department", "eq", `\q`)}},
		"department:eq:\\\\\\\\":              {filters: []filter.Expression{fx("department", "eq", `\\`)}},
		"department:eq:é日本":                   {filters: []filter.Expression{fx("department", "eq", "é日本")}},
		"department:ne:\u2603 and \U0001F44D": {filters: []filter.Expression{fx("department", "ne", "\u2603 and \U0001F44D")}},
	} {
		s, f, err := ParseDestinationQuery(q, nil)
		if err != nil || s != w.search || !reflect.DeepEqual(f, w.filters) {
			t.Errorf("%q: got %q %v %v, want %q %v", q, s, f, err, w.search, w.filters)
		}
	}
	for _, q := range []string{"~", "~a\n~b", "==", "department:like:x", "department:eq:", "department:eq:a\x00b", "department:eq:a\tb", "~a\x1b]52;c;x\x07", `department:eq:a\nb`, `~a\r`} {
		if s, f, err := ParseDestinationQuery(q, nil); err == nil {
			t.Errorf("%q should fail, got %q %v", q, s, f)
		}
	}
	// fields restricts filters; search never needs a field
	if _, _, err := ParseDestinationQuery("nope:eq:1", []string{"os"}); err == nil {
		t.Error("unknown field accepted")
	}
	if _, _, err := ParseDestinationQuery("os:eq:1\n~x", []string{"os"}); err != nil {
		t.Error(err)
	}
	// Encode is the inverse: chips in order, then the search.
	got := EncodeDestinationQuery("s", []filter.Expression{fx("a", "eq", "x:y"), fx("b", "lte", "1\n2")})
	if got != "a:eq:x:y\nb:lte:1\\n2\n~s" {
		t.Errorf("encoded %q", got)
	}
	if EncodeDestinationQuery("", nil) != "" {
		t.Error("empty query must encode to empty text")
	}
}

// Destination.Validate, Pin and FromSession agree on what a hand-built query is.
func TestDestinationQueryValidation(t *testing.T) {
	scope := config.PinScope{Profile: "prod", OrgID: "org-1", Region: "us"}
	ok := func(q string) Destination {
		return Destination{Destination: session.Destination{Resource: "users", Query: q}, Label: "l"}
	}
	for _, q := range []string{"department:eq:Eng", "department:eq:Eng\n~bob", "~bob", "department=Eng\nemail!=x"} {
		if err := ok(q).Validate(); err != nil {
			t.Errorf("%q: %v", q, err)
		}
		if _, err := ok(q).Pin(scope); err != nil {
			t.Errorf("%q: pin: %v", q, err)
		}
	}
	for _, q := range []string{"password:eq:x", "api_key:eq:x\n~y", "name:like:x", "~a\n~b", "==", "x:eq:\x1b"} {
		if err := ok(q).Validate(); err == nil {
			t.Errorf("%q validated", q)
		}
		if _, err := ok(q).Pin(scope); err == nil {
			t.Errorf("%q pinned", q)
		}
	}
	// Sort alone is a query; a credential-looking sort is refused like a pin's.
	if err := (Destination{Destination: session.Destination{Resource: "users", Sort: "-username"}}).Validate(); err != nil {
		t.Error(err)
	}
	if err := (Destination{Destination: session.Destination{Resource: "users", Sort: "password"}}).Validate(); err == nil {
		t.Error("credential sort validated")
	}
	// FromSession writes the canonical form.
	d, err := FromSession(session.Destination{Resource: "users", Query: " department=Eng \n\n ~bob "})
	if err != nil || d.Query != "department:eq:Eng\n~bob" {
		t.Errorf("%+v %v", d, err)
	}
}
