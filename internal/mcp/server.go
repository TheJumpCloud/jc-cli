// Package mcp provides the MCP (Model Context Protocol) server for jc.
// It wraps the CLI infrastructure to expose JumpCloud operations as MCP tools
// and resources over stdio and SSE transports.
package mcp

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/version"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server wraps the MCP SDK server with rate limiting and audit logging.
type Server struct {
	mcpServer  *mcp.Server
	limiter    *rateLimiter
	auditLog   *auditLogger
	readOnly   bool
	toolFilter *toolFilter
	stepUp     stepUpAuthenticator
	signer     manifestSigner
	toolNames  []string // registered tool names, in registration order

	// hiddenWrites names the write tools read-only mode did not register.
	hiddenWrites map[string]bool

	mu       sync.Mutex
	listener net.Listener // SSE listener, set during RunSSE
}

// Options configures the MCP server.
type Options struct {
	// RateLimit is the maximum tool calls per minute. 0 means default (60).
	RateLimit int
	// ReadOnly lists only read tools: write tools are not registered, and a call to one by name is refused.
	ReadOnly bool
	// AuditEnabled enables audit logging. When false and AuditLogPath is empty,
	// no audit log file is created.
	AuditEnabled bool
	// AuditLogPath overrides the default audit log path. If set, audit logging
	// is enabled regardless of AuditEnabled.
	AuditLogPath string
	// AllowedTools is a list of glob patterns for tools that are allowed.
	// If empty, all tools are allowed (subject to BlockedTools).
	AllowedTools []string
	// BlockedTools is a list of glob patterns for tools that are blocked.
	// Block list takes precedence over allow list.
	BlockedTools []string
	// RequireStepUp gates every destructive tool invocation (any tool
	// argument carrying Execute: true) behind a fresh proof of operator
	// presence. When true, the server prompts on its controlling TTY for
	// the last 6 chars of StepUpAPIKey before each destructive call.
	RequireStepUp bool
	// StepUpAPIKey is the credential the TTY authenticator uses to derive
	// the prompt's expected answer. Typically the same key the server is
	// authenticated with (config.APIKey()). Required when RequireStepUp
	// is true; ignored otherwise.
	StepUpAPIKey string
	// StepUpAuthenticator selects which step-up channel handles the
	// challenge. Empty or "auto" picks the strongest available channel
	// (Touch ID on darwin, TTY everywhere else). "tty" forces the API
	// key last-N prompt; "touchid" pins the biometric path with TTY as
	// runtime fallback if biometrics are unavailable. "webhook" routes
	// the approval out-of-band to ApprovalWebhookURL (KLA-413).
	StepUpAuthenticator string
	// ApprovalWebhookURL is the operator-configured destination for
	// out-of-band approval requests when StepUpAuthenticator is
	// "webhook". The MCP server POSTs the redacted op envelope here and
	// blocks on the verdict callback. Required when authenticator is
	// "webhook"; ignored otherwise.
	ApprovalWebhookURL string
	// ApprovalCallbackAddr is the loopback listen address for inbound
	// verdicts from the receiver. Empty defaults to "127.0.0.1:0" so
	// the kernel picks an ephemeral port. Ignored unless the webhook
	// authenticator is selected.
	ApprovalCallbackAddr string
	// ApprovalTimeout is how long the webhook authenticator waits for
	// a verdict before failing closed (timeout = deny). Zero defaults
	// to 5 minutes. Ignored unless the webhook authenticator is
	// selected.
	ApprovalTimeout time.Duration
	// stepUp injects a custom authenticator. Reserved for tests within
	// the mcp package; production callers configure step-up via
	// RequireStepUp + StepUpAPIKey.
	stepUp stepUpAuthenticator
	// SignDestructiveOps enables Ed25519 op-envelope signing — every
	// successful destructive op (any tool input with Execute: true) is
	// recorded in ~/.config/jc/mcp-audit-signed.log with a per-profile
	// signature. Verifiable post-hoc via `jc audit verify`. Layers on
	// top of (does not replace) RequireStepUp. Default false.
	SignDestructiveOps bool
	// SigningProfile selects which profile's keychain entry holds the
	// signing key. Empty defaults to the active profile. Required when
	// SignDestructiveOps is true.
	SigningProfile string
	// signer injects a custom manifestSigner. Reserved for tests.
	signer manifestSigner
}

// nowFunc is overridable for tests.
var nowFunc = time.Now

// NewServer creates a new MCP server with the given options. Returns an
// error only when a step-up authenticator that's fallible at
// construction time (currently: webhook) fails to start — for example
// because the operator left ApprovalWebhookURL empty or the loopback
// listener can't bind. Callers that want to keep the existing
// always-succeeds shape (tests, prior callers) can use
// MustNewServer instead.
func NewServer(opts Options) (*Server, error) {
	if opts.RateLimit <= 0 {
		opts.RateLimit = 60
	}

	// Create slog logger that writes to stderr (not stdout, which is the JSON-RPC stream).
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	// Declare support for the MCP Apps extension so clients (Claude, VS Code
	// Copilot, etc.) know to fetch ui:// resources and render them in a
	// sandboxed iframe. Without this, the _meta.ui.resourceUri on tool
	// definitions is silently ignored by the client per the MCP extension
	// handshake rules. See:
	// https://modelcontextprotocol.io/extensions/client-matrix
	caps := &mcp.ServerCapabilities{}
	caps.AddExtension("io.modelcontextprotocol/ui", map[string]any{})

	mcpServer := mcp.NewServer(
		&mcp.Implementation{
			Name: "jc",
			// Describe, not Number: this is the version an MCP client reads
			// programmatically to record which build it tested against.
			Version: version.Describe(),
		},
		&mcp.ServerOptions{
			Instructions: "JumpCloud CLI MCP server. Manage users, devices, groups, policies, commands, and more.",
			Logger:       logger,
			Capabilities: caps,
		},
	)

	var al *auditLogger
	if opts.AuditEnabled || opts.AuditLogPath != "" {
		auditPath := opts.AuditLogPath
		if auditPath == "" {
			auditPath = filepath.Join(config.ConfigDir(), "mcp-audit.log")
		}
		al = newAuditLogger(auditPath)
	} else {
		al = &auditLogger{} // no-op: enc is nil, log() returns early
	}

	// Resolve the profile once for both consumers (step-up + signer).
	// SigningProfile is the explicit opt-in; empty means "use the active
	// profile." Pre-KLA-420 this fallback lived only in the signer block,
	// so a webhook-only setup (no signing) emitted `"profile": ""` in
	// every outbound envelope. Receivers keying on profile (Slack bot
	// routing rules, audit dashboards) saw empty strings.
	profile := opts.SigningProfile
	if profile == "" {
		profile = config.ActiveProfile()
	}

	stepUp := opts.stepUp
	if stepUp == nil {
		su, err := newStepUp(stepUpConfig{
			Required:            opts.RequireStepUp,
			APIKey:              opts.StepUpAPIKey,
			AuthenticatorPref:   opts.StepUpAuthenticator,
			Profile:             profile,
			WebhookURL:          opts.ApprovalWebhookURL,
			WebhookCallbackAddr: opts.ApprovalCallbackAddr,
			WebhookTimeout:      opts.ApprovalTimeout,
		})
		if err != nil {
			return nil, err
		}
		stepUp = su
	}

	signer := opts.signer
	if signer == nil {
		signer = newSigner(opts.SignDestructiveOps, profile)
	}

	s := &Server{
		mcpServer:  mcpServer,
		limiter:    newRateLimiter(opts.RateLimit),
		auditLog:   al,
		readOnly:   opts.ReadOnly,
		toolFilter: newToolFilter(opts.AllowedTools, opts.BlockedTools),
		stepUp:     stepUp,
		signer:     signer,
	}

	if s.readOnly {
		mcpServer.AddReceivingMiddleware(s.readOnlyMiddleware)
	}

	s.registerTools()
	s.registerResources()
	s.registerPrompts()

	return s, nil
}

// MustNewServer is the construction-error-elides variant for test code
// and call sites that don't configure the fallible authenticators. Panics
// on error; production callers should use NewServer and surface the
// error to the operator with a clear "fix your config" message.
func MustNewServer(opts Options) *Server {
	s, err := NewServer(opts)
	if err != nil {
		panic(fmt.Sprintf("mcp.NewServer: %v", err))
	}
	return s
}

// stepUpCloser is satisfied by step-up authenticators that own resources
// the Server needs to release on shutdown (the webhook authenticator's
// loopback HTTP listener is the only one today). The Server defers Close
// on every transport entry point so the listener is gone before the
// process exits.
type stepUpCloser interface {
	Close() error
}

// shutdownStepUp closes the step-up authenticator if it owns resources.
// No-op when the authenticator is noop/TTY/Touch ID, since those have
// nothing to release.
func (s *Server) shutdownStepUp() {
	if c, ok := s.stepUp.(stepUpCloser); ok {
		_ = c.Close()
	}
}

// Run starts the MCP server on stdio transport. It blocks until the client
// disconnects or the context is cancelled.
func (s *Server) Run(ctx context.Context) error {
	defer s.auditLog.close()
	defer s.shutdownStepUp()
	return s.mcpServer.Run(ctx, &mcp.StdioTransport{})
}

// RunWithTransport starts the MCP server with a custom transport (for testing).
func (s *Server) RunWithTransport(ctx context.Context, t mcp.Transport) error {
	defer s.auditLog.close()
	defer s.shutdownStepUp()
	return s.mcpServer.Run(ctx, t)
}

// MCPServer returns the underlying MCP server (for testing).
func (s *Server) MCPServer() *mcp.Server {
	return s.mcpServer
}

// ListToolNames returns the names of all registered tools, sorted.
func (s *Server) ListToolNames() []string {
	sorted := make([]string, len(s.toolNames))
	copy(sorted, s.toolNames)
	sort.Strings(sorted)
	return sorted
}

// SSEConfig configures the SSE HTTP server.
type SSEConfig struct {
	// Addr is the listen address (e.g., ":8080").
	Addr string
	// CORSOrigin is the allowed CORS origin. Empty means no CORS headers.
	CORSOrigin string
	// TLSCert is the path to the TLS certificate file.
	TLSCert string
	// TLSKey is the path to the TLS private key file.
	TLSKey string
	// APIKey is the required API key for authentication. Empty means no auth.
	APIKey string
}

// buildHTTPServer creates an http.Server with hardened timeout and header settings.
func buildHTTPServer(cfg SSEConfig, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MB
	}
}

// RunSSE starts the MCP server as an HTTP+SSE server. It blocks until the
// context is cancelled or the server encounters a fatal error.
func (s *Server) RunSSE(ctx context.Context, cfg SSEConfig) error {
	defer s.auditLog.close()
	defer s.shutdownStepUp()

	handler := mcp.NewSSEHandler(func(r *http.Request) *mcp.Server {
		return s.mcpServer
	}, nil)

	// Wrap with auth middleware if an API key is configured.
	var h http.Handler = handler
	if cfg.APIKey != "" {
		h = s.authMiddleware(cfg.APIKey, h)
	}

	// Wrap with CORS middleware if configured.
	if cfg.CORSOrigin != "" {
		h = corsMiddleware(cfg.CORSOrigin, h)
	}

	srv := buildHTTPServer(cfg, h)

	// Configure TLS if cert and key are provided.
	if cfg.TLSCert != "" && cfg.TLSKey != "" {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
		if err != nil {
			return fmt.Errorf("loading TLS certificate: %w", err)
		}
		srv.TLSConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
	}

	// Listen on the configured address.
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	}

	// Store the listener for test access.
	s.mu.Lock()
	s.listener = ln
	s.mu.Unlock()

	// Start graceful shutdown goroutine.
	go func() {
		<-ctx.Done()
		srv.Close()
	}()

	if srv.TLSConfig != nil {
		tlsLn := tls.NewListener(ln, srv.TLSConfig)
		err = srv.Serve(tlsLn)
	} else {
		err = srv.Serve(ln)
	}

	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

// RunStreamableHTTP starts the MCP server as a Streamable HTTP server.
// This transport is required for Claude Desktop custom connectors and MCP Apps rendering.
func (s *Server) RunStreamableHTTP(ctx context.Context, cfg SSEConfig) error {
	defer s.auditLog.close()
	defer s.shutdownStepUp()

	opts := &mcp.StreamableHTTPOptions{
		// Disable DNS rebinding protection so tunneled requests (e.g. cloudflared)
		// with non-localhost Host headers are accepted.
		DisableLocalhostProtection: true,
		// Stateless skips Mcp-Session-Id validation. Browser clients cannot
		// send custom headers on EventSource (the GET SSE stream), so strict
		// session validation breaks basic-host, MCP Apps UIs, etc. The trade-
		// off is that server→client requests are rejected, but MCP Apps only
		// use client-initiated tool calls and resource reads.
		Stateless: true,
	}
	// When CORS is explicitly configured, the operator wants browser clients
	// to connect (basic-host, MCP Apps UIs, web dashboards). The SDK's default
	// CrossOriginProtection rejects such requests via Sec-Fetch-Site with 403
	// "cross-origin request detected". Bypass the check on /mcp — that's the
	// only path we mount, and CORS headers still enforce origin policy.
	if cfg.CORSOrigin != "" {
		cop := http.NewCrossOriginProtection()
		cop.AddInsecureBypassPattern("/mcp")
		opts.CrossOriginProtection = cop
	}

	handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return s.mcpServer
	}, opts)

	var h http.Handler = handler
	if cfg.APIKey != "" {
		h = s.authMiddleware(cfg.APIKey, h)
	}
	if cfg.CORSOrigin != "" {
		h = corsMiddleware(cfg.CORSOrigin, h)
	}

	// Mount handler at /mcp path.
	mux := http.NewServeMux()
	mux.Handle("/mcp", h)

	srv := buildHTTPServer(cfg, mux)

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	}

	s.mu.Lock()
	s.listener = ln
	s.mu.Unlock()

	go func() {
		<-ctx.Done()
		srv.Close()
	}()

	fmt.Fprintf(os.Stderr, "MCP Streamable HTTP server listening on http://%s/mcp\n", ln.Addr())

	err = srv.Serve(ln)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

// Listener returns the active SSE listener address, or nil if not running.
func (s *Server) Listener() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return s.listener.Addr()
	}
	return nil
}

// authMiddleware returns an HTTP handler that validates the API key from
// x-api-key header or Authorization: Bearer header.
func (s *Server) authMiddleware(apiKey string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-api-key")
		if key == "" {
			auth := r.Header.Get("Authorization")
			if len(auth) > 7 && auth[:7] == "Bearer " {
				key = auth[7:]
			}
		}
		if key != apiKey {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// corsMiddleware adds CORS headers to HTTP responses.
func corsMiddleware(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		// Streamable HTTP clients send several custom headers: Mcp-Session-Id,
		// Mcp-Protocol-Version, Last-Event-ID. The wildcard covers all of
		// those plus x-api-key. Authorization must be listed explicitly — per
		// the Fetch spec it's a special-cased header that wildcards don't
		// cover (https://fetch.spec.whatwg.org/#cors-safelisted-request-header)
		// and browser clients using Authorization: Bearer would otherwise fail
		// the preflight even though authMiddleware accepts it.
		w.Header().Set("Access-Control-Allow-Headers", "*, Authorization")
		// Clients need to read Mcp-Session-Id from the initialize response
		// to echo it back on subsequent requests.
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// rateLimiter implements a token-bucket rate limiter for tool calls.
type rateLimiter struct {
	mu         sync.Mutex
	maxPerMin  int
	timestamps []time.Time
}

func newRateLimiter(maxPerMin int) *rateLimiter {
	return &rateLimiter{
		maxPerMin:  maxPerMin,
		timestamps: make([]time.Time, 0, maxPerMin),
	}
}

// allow checks if a tool call is allowed under the rate limit.
// Returns an error if the rate limit is exceeded.
func (rl *rateLimiter) allow() error {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := nowFunc()
	cutoff := now.Add(-time.Minute)

	// Prune old timestamps.
	pruned := rl.timestamps[:0]
	for _, ts := range rl.timestamps {
		if ts.After(cutoff) {
			pruned = append(pruned, ts)
		}
	}
	rl.timestamps = pruned

	if len(rl.timestamps) >= rl.maxPerMin {
		return fmt.Errorf("rate limit exceeded: %d calls/minute", rl.maxPerMin)
	}

	rl.timestamps = append(rl.timestamps, now)
	return nil
}

// auditLogger writes tool call records to a log file.
type auditLogger struct {
	mu   sync.Mutex
	file *os.File
	enc  *json.Encoder
}

// auditEntry represents a single tool call in the audit log.
type auditEntry struct {
	Timestamp  string          `json:"timestamp"`
	Tool       string          `json:"tool"`
	Parameters json.RawMessage `json:"parameters"`
	Success    bool            `json:"success"`
	Error      string          `json:"error,omitempty"`
}

func newAuditLogger(path string) *auditLogger {
	al := &auditLogger{}
	// Ensure directory exists.
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not create audit log directory: %v\n", err)
		return al
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not open audit log: %v\n", err)
		return al
	}
	al.file = f
	al.enc = json.NewEncoder(f)
	return al
}

// sensitiveParamKeys are parameter names that should be redacted in audit
// logs and in the signed manifests of destructive operations.
//
// `pin` was added when the Apple MDM device actions landed, after a security
// review caught the leak: apple_mdm_device_erase and apple_mdm_device_lock
// were the first tools to take a credential as an argument, and a six-digit
// PIN is the only way past a locked Mac's firmware lock. Without the entry it
// was written to the audit log in clear text, verified by reading the file —
// see TestAuditLogDoesNotRecordADeviceLockPIN.
//
// This map is an INCLUSION LIST, which fails open: a parameter nobody adds
// here is logged verbatim. TestEverySecretishToolArgumentIsRedacted closes
// that loop structurally — a new argument whose name looks like a credential
// must be either listed here or explicitly declared not to be one.
var sensitiveParamKeys = map[string]bool{
	"shared_secret": true,
	"password":      true,
	"api_key":       true,
	"public_key":    true,
	"client_secret": true,
	"clientSecret":  true,
	"sharedSecret":  true,
	"apiKey":        true,
	"publicKey":     true,
	"token":         true,
	"pin":           true,
	"lock_pin":      true,
	"lockPin":       true,
	"passcode":      true,
	"secret":        true,
	// auth_token is notification_channels_create's webhook bearer token. It
	// was already being written to the audit log in clear text before the
	// Apple MDM actions existed; TestEverySecretishToolArgumentIsRedacted
	// found it on its first run, which is the argument for having the test.
	"auth_token": true,
	"authToken":  true,
}

// redactParams replaces sensitive parameter values in a JSON object with a placeholder.
func redactParams(raw json.RawMessage) json.RawMessage {
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	for k := range m {
		if sensitiveParamKeys[k] {
			m[k] = "****REDACTED****"
		}
	}
	out, _ := json.Marshal(m)
	return out
}

func (al *auditLogger) log(tool string, params json.RawMessage, success bool, errMsg string) {
	al.mu.Lock()
	defer al.mu.Unlock()
	if al.enc == nil {
		return
	}
	_ = al.enc.Encode(auditEntry{
		Timestamp:  nowFunc().UTC().Format(time.RFC3339),
		Tool:       tool,
		Parameters: redactParams(params),
		Success:    success,
		Error:      errMsg,
	})
}

func (al *auditLogger) close() {
	al.mu.Lock()
	defer al.mu.Unlock()
	if al.file != nil {
		al.file.Close()
		al.file = nil
		al.enc = nil
	}
}
