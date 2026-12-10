package screen

import (
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// recipeDeniedFlags change the effective tenant or credentials of a step.
// Everything else (-o, --fields, --filter, --force, ...) is ordinary.
var recipeDeniedFlags = map[string]bool{
	"org": true, "profile": true, "profiles": true, "api-key": true,
	"region": true, "service-account": true,
}

// recipeHostFlag matches host/endpoint override flags (the root has none today).
func recipeHostFlag(name string) bool {
	for _, frag := range []string{"base-url", "token-url", "oauth", "insights-url", "api-base"} {
		if strings.Contains(name, frag) {
			return true
		}
	}
	return false
}

// RecipeStepPolicy decides whether one recipe step may run under sess. It
// returns the canonical command path ("jc users list"). Unknown commands,
// identity/credential flags and, for sessions that cannot write, any step that
// is not read-only are denied.
func RecipeStepPolicy(sess *session.Session, args []string) (string, error) {
	// Longest leading run of non-flag tokens that the manifest knows is the command.
	n := 0
	for n < len(args) && !strings.HasPrefix(args[n], "-") {
		n++
	}
	path, class := "", ""
	for k := n; k >= 1; k-- {
		p := "jc " + strings.Join(args[:k], " ")
		if c, ok := sess.Class(p); ok {
			path, class = p, c
			break
		}
	}
	if path == "" {
		return "", fmt.Errorf("recipe step is not a recognized command")
	}
	for _, arg := range args[len(strings.Fields(path))-1:] {
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			continue
		}
		// No "--" cut-off: pflag lets a value-taking flag swallow "--" as its value
		// ("--fields -- --org x"), so tokens after it can still be real flags.
		name := strings.TrimLeft(arg, "-")
		name, _, _ = strings.Cut(name, "=")
		if recipeDeniedFlags[name] || recipeHostFlag(name) {
			return "", fmt.Errorf("recipe step flag --%s is not permitted", name)
		}
	}
	switch class {
	case "read-only":
		if sess == nil || sess.Profile() == "" {
			return "", fmt.Errorf("recipe steps blocked: no profile is attached to this session")
		}
	case "mutating", "destructive":
		if path == "jc multi" || strings.HasPrefix(path, "jc recipe ") {
			return "", fmt.Errorf("%s cannot run inside a recipe", path)
		}
		if !sess.Writable() {
			return "", fmt.Errorf("profile %q does not permit tenant writes", sess.Profile())
		}
	default:
		return "", fmt.Errorf("%s cannot run inside a recipe", path)
	}
	return path, nil
}
