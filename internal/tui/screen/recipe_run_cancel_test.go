package screen

import (
	"io"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

func TestRecipeDispatcherAfterDispose(t *testing.T) {
	r := &recipe.Recipe{Name: "test", Steps: []recipe.Step{{Name: "first", Command: "users list"}, {Name: "second", Command: "users delete bob"}}}
	s := NewRecipeRunScreen(r, nil, false)
	s.SetSession(session.New(session.Options{Profile: "test", Lookup: func(path string) (string, bool) {
		if path == "jc users list" {
			return "read-only", true
		}
		return "destructive", true
	}}))
	s.Init()
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	dispatch := s.guardDispatcher(func([]string) (string, error) {
		calls.Add(1)
		close(entered)
		<-release
		return "", nil
	})
	go func() { defer close(done); _, _ = r.Execute(dispatch, nil, io.Discard) }()
	<-entered
	disposed := make(chan struct{})
	go func() { s.Dispose(); close(disposed) }()
	for !s.disposed.Load() {
		runtime.Gosched()
	}
	close(release)
	<-disposed
	<-done
	if calls.Load() != 1 {
		t.Fatalf("expected only first step dispatched, got %d", calls.Load())
	}
}
