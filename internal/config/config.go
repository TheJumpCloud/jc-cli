package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/keychain"
	"github.com/spf13/viper"
	"golang.org/x/term"
)

// DefaultConfig is the YAML content written when no config file exists.
const DefaultConfig = `# jc — JumpCloud CLI configuration
# See: jc config view

active_profile: default

defaults:
  output: json
  limit: 100
  confirm_destructive: true
  color: true
  pager: ""

cache:
  enabled: true
  ttl: 300
  directory: ""

mcp:
  rate_limit: 60
  read_only: false
  audit_log: true
  plan_first: true
  require_step_up_for_destructive: false
  step_up_authenticator: auto
  sign_destructive_ops: false

profiles:
  default:
    api_key: ""
    org_id: ""
`

// ConfigDir returns the directory where the config file lives.
// Priority: JC_CONFIG env (parent dir), XDG_CONFIG_HOME/jc, ~/.config/jc.
func ConfigDir() string {
	if p := os.Getenv("JC_CONFIG"); p != "" {
		return filepath.Dir(p)
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "jc")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "jc")
}

// ConfigPath returns the full path to the config file.
func ConfigPath() string {
	if p := os.Getenv("JC_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(ConfigDir(), "config.yaml")
}

// ensureConfigFile creates the config directory and a default config file
// if they do not already exist. Directory gets 0700, file gets 0600.
func ensureConfigFile() error {
	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("cannot create config directory %s: %w", dir, err)
	}

	path := ConfigPath()
	if _, err := os.Stat(path); err == nil {
		return nil // file already exists
	}

	if err := os.WriteFile(path, []byte(DefaultConfig), 0600); err != nil {
		return fmt.Errorf("cannot write default config to %s: %w", path, err)
	}
	return nil
}

// setDefaults registers Viper defaults so values are available even without
// a config file.
func setDefaults() {
	viper.SetDefault("active_profile", "default")
	viper.SetDefault("defaults.output", "json")
	viper.SetDefault("defaults.limit", 100)
	viper.SetDefault("defaults.confirm_destructive", true)
	viper.SetDefault("defaults.color", true)
	viper.SetDefault("defaults.pager", "")

	// The launch update check. On by default, and suppressed automatically
	// whenever stderr is not a terminal, in CI, under --quiet, and in
	// `mcp serve` — so it never reaches a pipeline or a protocol stream.
	viper.SetDefault("update.check", true)
	viper.SetDefault("cache.enabled", true)
	viper.SetDefault("cache.ttl", 300)
	viper.SetDefault("cache.directory", "")
	viper.SetDefault("mcp.rate_limit", 60)
	viper.SetDefault("mcp.read_only", false)
	viper.SetDefault("mcp.audit_log", true)
	viper.SetDefault("mcp.plan_first", true)
	viper.SetDefault("mcp.require_step_up_for_destructive", false)
	viper.SetDefault("mcp.step_up_authenticator", "auto")
	viper.SetDefault("mcp.sign_destructive_ops", false)
	viper.SetDefault("ask.provider", "disabled")
	viper.SetDefault("ask.api_key", "")
	viper.SetDefault("ask.model", "")
	viper.SetDefault("ask.url", "")
	viper.SetDefault("ask.max_commands", 10)
	viper.SetDefault("ask.confirm_before_execute", true)
}

// bindEnvVars registers explicit mappings from environment variable names
// to Viper config keys. This allows user-friendly env var names like
// JC_OUTPUT to map to nested keys like defaults.output, and ensures
// keys like api_key and org_id are accessible even without config file entries.
func bindEnvVars() {
	// JC_API_KEY → api_key (top-level override, highest priority for auth)
	_ = viper.BindEnv("api_key", "JC_API_KEY")

	// JC_ORG_ID → org_id (top-level override)
	_ = viper.BindEnv("org_id", "JC_ORG_ID")

	// JC_PROFILE → active_profile
	_ = viper.BindEnv("active_profile", "JC_PROFILE")

	// JC_OUTPUT → defaults.output (shortcut so users don't need JC_DEFAULTS_OUTPUT)
	_ = viper.BindEnv("defaults.output", "JC_OUTPUT")

	// JC_NO_COLOR → no_color
	_ = viper.BindEnv("no_color", "JC_NO_COLOR")

	// JC_ASK_API_KEY → ask.api_key
	_ = viper.BindEnv("ask.api_key", "JC_ASK_API_KEY")
}

// Init sets up Viper with defaults, creates the config file if missing,
// and reads it. Returns an error only for invalid YAML; a missing file
// is handled by auto-creation.
func Init() error {
	persistedMu.Lock()
	persisted = map[string]any{} // a fresh load starts with nothing explicitly set
	persistedMu.Unlock()
	setDefaults()

	viper.SetEnvPrefix("JC")
	viper.AutomaticEnv()
	bindEnvVars()

	// Create config file on first run if it doesn't exist.
	if err := ensureConfigFile(); err != nil {
		// Non-fatal: log and continue with defaults.
		fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
	}

	// Configure Viper to read the config file.
	cfgPath := ConfigPath()
	viper.SetConfigFile(cfgPath)

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); ok {
			return nil // no config is fine, we have defaults
		}
		return fmt.Errorf("error reading config file %s: %w", cfgPath, err)
	}

	return nil
}

// ActiveProfile returns the name of the currently active profile.
// Priority: JC_PROFILE env var > config file active_profile > "default".
func ActiveProfile() string {
	return viper.GetString("active_profile")
}

// APIKey returns the API key to use for authentication.
// Priority: JC_API_KEY env var > active profile's api_key in config.
// If the config value is a keychain reference (keychain://jc/<profile>),
// the actual key is retrieved from the OS keychain transparently.
func APIKey() string {
	// JC_API_KEY (bound to "api_key") takes highest priority.
	// Env var values are always plaintext, never keychain refs.
	if key := viper.GetString("api_key"); key != "" {
		return key
	}
	// Fall back to the active profile's api_key.
	profile := ActiveProfile()
	value := viper.GetString("profiles." + profile + ".api_key")
	if value == "" {
		return ""
	}

	// Resolve keychain references transparently.
	resolved, err := keychain.Resolve(value)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not retrieve API key from keychain: %v\n", err)
		return ""
	}
	return resolved
}

// AuthMethod returns the authentication method for the active profile.
// Returns "service_account" if configured, otherwise "api_key" (default).
func AuthMethod() string {
	profile := ActiveProfile()
	method := viper.GetString("profiles." + profile + ".auth_method")
	if method == "service_account" {
		return "service_account"
	}
	return "api_key"
}

// ProfileRoleReadOnly is the role value that constrains a profile to
// read-only operations. When the active profile carries this role, the
// MCP server boots with ReadOnly=true regardless of the --read-only flag.
const ProfileRoleReadOnly = "read_only"

// ProfileRole returns the role assigned to the named profile. An empty
// string means the profile has no role and behaves normally. The only
// non-empty value currently understood is ProfileRoleReadOnly.
func ProfileRole(profile string) string {
	if profile == "" {
		profile = ActiveProfile()
	}
	return viper.GetString("profiles." + profile + ".auth_profile_role")
}

// IsReadOnlyProfile returns true if the active profile is bound to
// read-only operations. Used by `jc mcp serve` to refuse mutation tools
// even if the operator forgot the --read-only flag.
func IsReadOnlyProfile() bool {
	return ProfileRole("") == ProfileRoleReadOnly
}

// SetProfileRole writes the role onto the named profile. Pass an empty
// role to clear it. Only ProfileRoleReadOnly (or "") is accepted today;
// unknown values return an error so the config doesn't carry typos that
// silently fail to enforce anything.
func SetProfileRole(profile, role string) error {
	if role != "" && role != ProfileRoleReadOnly {
		return fmt.Errorf("invalid profile role %q (must be %q or empty)", role, ProfileRoleReadOnly)
	}
	return SetProfileField(profile, "auth_profile_role", role)
}

// ClientID returns the OAuth 2.0 client ID for the active profile.
func ClientID() string {
	profile := ActiveProfile()
	return viper.GetString("profiles." + profile + ".client_id")
}

// ClientSecret returns the OAuth 2.0 client secret for the active profile.
// If the config value is a keychain reference, the actual secret is retrieved
// from the OS keychain transparently.
func ClientSecret() string {
	profile := ActiveProfile()
	value := viper.GetString("profiles." + profile + ".client_secret")
	if value == "" {
		return ""
	}

	// Resolve keychain references transparently.
	resolved, err := keychain.Resolve(value)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not retrieve client secret from keychain: %v\n", err)
		return ""
	}
	return resolved
}

// OrgID returns the organization ID.
// Priority: JC_ORG_ID env var > active profile's org_id in config.
func OrgID() string {
	if id := viper.GetString("org_id"); id != "" {
		return id
	}
	profile := ActiveProfile()
	return viper.GetString("profiles." + profile + ".org_id")
}

// Output returns the configured output format.
// Priority: --output flag > JC_OUTPUT env var > config defaults.output > "json".
func Output() string {
	return viper.GetString("defaults.output")
}

// isTerminalFunc abstracts TTY detection for testing. In production it uses
// golang.org/x/term.IsTerminal.
var isTerminalFunc = func(fd int) bool {
	return term.IsTerminal(fd)
}

// SetTerminalFuncForTest swaps TTY detection and returns a restore func.
// The update-check suppression rules depend on it, and getting one of those
// wrong puts a version notice into a pipeline — so they need testing.
func SetTerminalFuncForTest(f func(fd int) bool) func() {
	prev := isTerminalFunc
	isTerminalFunc = f
	return func() { isTerminalFunc = prev }
}

// IsStdoutTerminal returns true if stdout is connected to a terminal (TTY).
// When stdout is piped (|), redirected (>), or captured ($(...)), this
// returns false.
func IsStdoutTerminal() bool {
	return isTerminalFunc(int(os.Stdout.Fd()))
}

// IsStdinTerminal reports whether stdin is connected to a terminal.
//
// It decides whether a secret can be prompted for with echo off, or has to
// be read from a pipe — the two ways of supplying one that do not put it in
// argv, where it would reach shell history and every user's `ps`.
func IsStdinTerminal() bool {
	return isTerminalFunc(int(os.Stdin.Fd()))
}

// IsStderrTerminal reports whether stderr is connected to a terminal.
//
// Notices and prompts go to stderr, so when deciding whether anyone is there
// to read something, this is the stream that matters — a command whose stdout
// is piped into jq may still have a person watching stderr.
func IsStderrTerminal() bool {
	return isTerminalFunc(int(os.Stderr.Fd()))
}

// NoColor returns true if color output should be disabled.
// Color is disabled if:
//   - NO_COLOR env var is set (https://no-color.org/ standard)
//   - JC_NO_COLOR env var is set
//   - --no-color flag is passed
//   - defaults.color is false in config
//   - stdout is not a TTY (piped, redirected, or captured)
func NoColor() bool {
	// Check standard NO_COLOR env var (https://no-color.org/)
	if v := os.Getenv("NO_COLOR"); v != "" {
		return true
	}
	// Check JC_NO_COLOR (bound to "no_color" via BindEnv)
	if v := viper.GetString("no_color"); v != "" {
		return true
	}
	// Check --no-color flag (bound to "no-color" via flag binding or direct check)
	if viper.GetBool("no-color") {
		return true
	}
	// Check config defaults.color (inverted: color=false means no-color=true)
	if !viper.GetBool("defaults.color") {
		return true
	}
	// Auto-detect: disable color when stdout is not a terminal.
	if !IsStdoutTerminal() {
		return true
	}
	return false
}

// NoColorFromEnv returns true if color is disabled via environment variables
// (JC_NO_COLOR or NO_COLOR). This is useful for checking env-only state
// before flags are parsed.
func NoColorFromEnv() bool {
	if v := os.Getenv("NO_COLOR"); v != "" {
		return true
	}
	return strings.TrimSpace(os.Getenv("JC_NO_COLOR")) != ""
}

// SetProfileField sets a single field in a profile's config section and writes
// the config file. It reads the existing YAML, updates the specific field, and
// writes back atomically (via temp file + rename) to preserve file structure.
func SetProfileField(profile, key, value string) error {
	viperKey := fmt.Sprintf("profiles.%s.%s", profile, key)
	return PersistSet(viperKey, value)
}

// SetActiveProfile sets the active_profile field in the config file.
func SetActiveProfile(profile string) error {
	return PersistSet("active_profile", profile)
}

// RemoveProfileField removes a field from a profile by setting it to empty.
func RemoveProfileField(profile, key string) error {
	return SetProfileField(profile, key, "")
}

// ProfileNames returns the sorted list of configured profile names.
func ProfileNames() []string {
	m := viper.GetStringMap("profiles")
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// ProfileExists returns true if the named profile exists in the config.
func ProfileExists(name string) bool {
	m := viper.GetStringMap("profiles")
	_, ok := m[name]
	return ok
}

// OverrideActiveProfile temporarily overrides the active profile for the
// current process. This is used by the --org flag for per-command overrides.
// It sets the Viper key directly (no config file write).
func OverrideActiveProfile(profile string) {
	viper.Set("active_profile", profile)
}

// ValidConfigKeys lists all known dot-notation config keys that can be set
// via "jc config set". Profile-specific keys are excluded since they use
// SetProfileField directly.
var ValidConfigKeys = []string{
	"active_profile",
	"defaults.output",
	"defaults.limit",
	"defaults.confirm_destructive",
	"defaults.color",
	"defaults.pager",
	"cache.enabled",
	"cache.ttl",
	"cache.directory",
	"mcp.rate_limit",
	"mcp.read_only",
	"mcp.audit_log",
	"mcp.plan_first",
	"mcp.require_step_up_for_destructive",
	"mcp.step_up_authenticator",
	"mcp.sign_destructive_ops",
	"mcp.sse_port",
	"mcp.allowed_tools",
	"mcp.blocked_tools",
	"ask.provider",
	"ask.api_key",
	"ask.model",
	"ask.url",
	"ask.max_commands",
	"ask.confirm_before_execute",
	"tui.bookmarks",
}

// SetConfigValue sets a config key using dot notation and writes the config
// file atomically. It coerces string values to the appropriate type (bool/int)
// based on the key.
func SetConfigValue(key, value string) error {
	return PersistSet(key, coerceValue(key, value))
}

// coerceValue converts a string value to the appropriate Go type for known
// config keys. This ensures booleans are stored as true/false (not "true")
// and integers as numbers.
func coerceValue(key, value string) interface{} {
	switch key {
	case "defaults.limit", "cache.ttl", "mcp.rate_limit", "mcp.sse_port", "ask.max_commands":
		// Attempt int conversion.
		var n int
		if _, err := fmt.Sscanf(value, "%d", &n); err == nil {
			return n
		}
	case "defaults.confirm_destructive", "defaults.color", "cache.enabled",
		"mcp.read_only", "mcp.audit_log", "mcp.plan_first",
		"mcp.require_step_up_for_destructive", "mcp.sign_destructive_ops",
		"ask.confirm_before_execute":
		// Attempt bool conversion.
		switch strings.ToLower(value) {
		case "true", "1", "yes":
			return true
		case "false", "0", "no":
			return false
		}
	}
	return value
}

// MCPRateLimit returns the configured MCP rate limit (calls/minute).
func MCPRateLimit() int {
	return viper.GetInt("mcp.rate_limit")
}

// MCPReadOnly returns true if the MCP server should be read-only.
func MCPReadOnly() bool {
	return viper.GetBool("mcp.read_only")
}

// MCPAuditLog returns true if MCP audit logging is enabled.
func MCPAuditLog() bool {
	return viper.GetBool("mcp.audit_log")
}

// MCPPlanFirst returns true if destructive MCP tools should default to plan mode.
func MCPPlanFirst() bool {
	return viper.GetBool("mcp.plan_first")
}

// MCPRequireStepUp returns true if destructive MCP tool invocations
// (any tool argument with Execute: true) must clear a step-up
// authentication challenge before firing the underlying API call.
// When enabled, the chokepoint in addTypedTool blocks the call until
// the configured authenticator approves it.
func MCPRequireStepUp() bool {
	return viper.GetBool("mcp.require_step_up_for_destructive")
}

// MCPStepUpAuthenticator returns the configured step-up authenticator
// preference. Recognized values: "auto" (default — pick the strongest
// channel the platform offers; Touch ID on darwin, TTY elsewhere),
// "tty" (force the API-key last-N prompt), "touchid" (pin biometric
// path, fall back to TTY if biometrics are unavailable), "webhook"
// (out-of-band dual-control approval; see MCPApprovalWebhookURL).
func MCPStepUpAuthenticator() string {
	return viper.GetString("mcp.step_up_authenticator")
}

// MCPApprovalWebhookURL returns the destination URL the webhook
// step-up authenticator POSTs approval envelopes to. Required when
// MCPStepUpAuthenticator() is "webhook"; ignored otherwise.
func MCPApprovalWebhookURL() string {
	return viper.GetString("mcp.approval_webhook_url")
}

// MCPApprovalCallbackAddr returns the loopback listen address for
// inbound approval verdicts. Empty defaults to "127.0.0.1:0" so the
// kernel picks an ephemeral port. Pin to a specific port only when a
// receiver outside this host needs to reach it through a tunnel.
func MCPApprovalCallbackAddr() string {
	return viper.GetString("mcp.approval_callback_addr")
}

// MCPApprovalTimeout returns the per-request deadline for the webhook
// step-up authenticator. Zero defaults to 5 minutes (the spec default
// in KLA-413). Timeout = deny — fail closed so a missed approval never
// silently grants the call.
func MCPApprovalTimeout() time.Duration {
	return viper.GetDuration("mcp.approval_timeout")
}

// MCPSignDestructiveOps returns true if every successful destructive MCP
// op should produce a signed manifest in the audit log. Used by the
// chokepoint to opt the Ed25519 signer in.
func MCPSignDestructiveOps() bool {
	return viper.GetBool("mcp.sign_destructive_ops")
}

// SigningPubkey returns the Ed25519 public key (base64-encoded) recorded
// for the named profile. The pubkey is persisted to config so the
// `jc audit verify` command can validate the signature chain on first
// use without trusting the keychain. Empty string means no signing key
// has been generated for this profile yet.
func SigningPubkey(profile string) string {
	if profile == "" {
		profile = ActiveProfile()
	}
	return viper.GetString("profiles." + profile + ".signing_pubkey")
}

// SetSigningPubkey writes the (base64-encoded) public key to the named
// profile. Called once when the signer generates a fresh keypair on
// first destructive op.
func SetSigningPubkey(profile, pubkeyB64 string) error {
	return SetProfileField(profile, "signing_pubkey", pubkeyB64)
}

// MCPSSEPort returns the configured SSE transport port (default 8080).
func MCPSSEPort() int {
	port := viper.GetInt("mcp.sse_port")
	if port == 0 {
		return 8080
	}
	return port
}

// MCPAllowedTools returns the configured allowed tool patterns (whitelist).
// If empty, all tools are allowed (subject to blocked_tools).
func MCPAllowedTools() []string {
	return viper.GetStringSlice("mcp.allowed_tools")
}

// MCPBlockedTools returns the configured blocked tool patterns (blacklist).
func MCPBlockedTools() []string {
	return viper.GetStringSlice("mcp.blocked_tools")
}

// TUIBookmarks returns the pinned resource keys for the TUI home screen, in
// order and deduplicated. It reads tui.pins when present, else the legacy
// tui.bookmarks list; unreadable pins fall back to the legacy list.
func TUIBookmarks() []string {
	pins, err := loadAllPins()
	if err != nil {
		return viper.GetStringSlice("tui.bookmarks")
	}
	var keys []string
	for _, p := range pins {
		if p.Kind == PinResource {
			keys = append(keys, p.Resource)
		}
	}
	return keys
}

// SetTUIBookmarks persists the resource bookmarks, keeping object and query
// pins as they are. It migrates legacy bookmarks into tui.pins on first save
// and leaves tui.bookmarks untouched. Stored order is kept: resource pins that
// stay are updated in place, removed ones are dropped, and new ones go right
// after the last stored resource pin (at the front if there was none).
func SetTUIBookmarks(keys []string) error {
	_, err := SaveTUIBookmarks(keys)
	return err
}

// SaveTUIBookmarks is SetTUIBookmarks that also returns the legacy bookmark
// entries that could not become pins (computed before the save, while the
// legacy list is still the source).
func SaveTUIBookmarks(keys []string) (warnings []string, err error) {
	warnings = LegacyBookmarkWarnings()
	all, err := loadAllPins()
	if err != nil {
		return warnings, err
	}
	want := map[string]bool{}
	var added []string // wanted keys that are not stored yet, in the given order
	stored := map[string]bool{}
	last := -1
	for i, p := range all {
		if p.Kind == PinResource {
			stored[p.Resource] = true
			last = i
		}
	}
	for _, k := range keys {
		if k = strings.TrimSpace(k); k != "" && !want[k] {
			want[k] = true
			if !stored[k] {
				added = append(added, k)
			}
		}
	}
	newPins := func() (ps []Pin) {
		for _, k := range added {
			ps = append(ps, ResourcePin(k))
		}
		return ps
	}
	next := newPins()
	if last >= 0 {
		next = nil
	}
	for i, p := range all {
		if p.Kind != PinResource || want[p.Resource] {
			next = append(next, p)
		}
		if i == last {
			next = append(next, newPins()...)
		}
	}
	return warnings, writePins(next)
}

// IsValidConfigKey returns true if key is a known config key.
// Keys under "aliases." are always valid (user-defined alias names).
func IsValidConfigKey(key string) bool {
	if strings.HasPrefix(key, "aliases.") && len(key) > len("aliases.") {
		return true
	}
	for _, k := range ValidConfigKeys {
		if k == key {
			return true
		}
	}
	return false
}

// Aliases returns all configured aliases as a name→command map.
func Aliases() map[string]string {
	m := viper.GetStringMapString("aliases")
	return m
}

// persisted holds the keys a setter explicitly changed in this process.
// writeConfig saves only these on top of what is already on disk, never
// viper.AllSettings(), which also holds env-bound (JC_API_KEY) and flag-bound
// (--force, --plan) values that must not outlive the process.
var (
	persistedMu sync.Mutex
	persisted   = map[string]any{}
)

// flagMirrors are top-level keys that only ever mirror a global flag. Older
// builds copied them to disk, where force/plan then silently skip
// confirmations or turn every write into a dry run.
var flagMirrors = []string{"force", "plan", "dry-run", "verbose", "debug", "quiet", "non-interactive", "no-cache", "no-color"}

// PersistSet sets key in the live config and saves exactly that key to disk.
// Every viper.Set that must survive the process goes through here.
func PersistSet(key string, value any) error {
	viper.Set(key, value)
	return persist(key, value)
}

// persist records key=value and writes; on failure the record is rolled back
// so a later unrelated write cannot save a value whose own write failed.
func persist(key string, value any) error {
	key = strings.ToLower(key)
	persistedMu.Lock()
	prev, had := persisted[key]
	persisted[key] = value
	persistedMu.Unlock()
	err := writeConfig()
	if err != nil {
		persistedMu.Lock()
		if had {
			persisted[key] = prev
		} else {
			delete(persisted, key)
		}
		persistedMu.Unlock()
	}
	return err
}

// setNested stores value at the dotted path in m, replacing any subtree there.
func setNested(m map[string]any, key string, value any) {
	parts := strings.Split(key, ".")
	for _, p := range parts[:len(parts)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = value
}

// FileWarnings reports top-level keys in the config file that older builds
// leaked from the environment or flags and that now change behavior.
func FileWarnings() []string {
	v := viper.New()
	v.SetConfigFile(ConfigPath())
	if v.ReadInConfig() != nil {
		return nil
	}
	var w []string
	if v.IsSet("api_key") {
		w = append(w, "top-level api_key is set; it overrides every profile's key. Remove it unless you put it there on purpose")
	}
	for _, k := range []string{"force", "plan"} {
		if v.IsSet(k) {
			w = append(w, fmt.Sprintf("top-level %s is set (leaked by an older jc); remove it, or it changes every command", k))
		}
	}
	return w
}

// persistable returns what writeConfig saves: the file as it is on disk, minus
// stale flag-mirror keys, plus the explicitly set keys.
func persistable() (*viper.Viper, error) {
	onDisk := viper.New()
	onDisk.SetConfigFile(ConfigPath())
	if err := onDisk.ReadInConfig(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// Replacing a file we cannot parse would destroy whatever the user wrote.
		return nil, fmt.Errorf("cannot read existing config %s: %w", ConfigPath(), err)
	}
	doc := onDisk.AllSettings()
	for _, k := range flagMirrors {
		if !IsValidConfigKey(k) {
			delete(doc, k)
		}
	}
	persistedMu.Lock()
	for k, v := range persisted {
		setNested(doc, k, v)
	}
	persistedMu.Unlock()
	v := viper.New()
	if err := v.MergeConfigMap(doc); err != nil {
		return nil, err
	}
	return v, nil
}

// writeConfig writes the persistable config to the config file atomically.
func writeConfig() error {
	cfgPath := ConfigPath()

	// Ensure the directory exists.
	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("cannot create config directory: %w", err)
	}

	v, err := persistable()
	if err != nil {
		return err
	}

	// Write to a temp file first, then rename for atomicity.
	// Use .yaml extension so Viper recognizes the config format.
	tmp := cfgPath + ".tmp.yaml"
	if err := v.WriteConfigAs(tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("failed to write config: %w", err)
	}

	// Set restrictive permissions on the temp file.
	if err := os.Chmod(tmp, 0600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("failed to set config permissions: %w", err)
	}

	if err := os.Rename(tmp, cfgPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("failed to save config: %w", err)
	}

	return nil
}
