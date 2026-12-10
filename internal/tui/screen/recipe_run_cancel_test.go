package screen

import (
	"sync/atomic"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
)

func TestRecipeDispatcherAfterDispose(t *testing.T) {
	s := NewRecipeRunScreen(&recipe.Recipe{}, nil, false)
	var calls atomic.Int32
	dispatch := s.guardDispatcher(func([]string) (string, error) {
		calls.Add(1)
		return "", nil
	})
	s.Dispose()
	if _, err := dispatch([]string{"users", "delete", "bob"}); err == nil {
		t.Fatal("dispatch after disposal succeeded")
	}
	if calls.Load() != 0 {
		t.Fatal("dispatcher called after disposal")
	}
}
