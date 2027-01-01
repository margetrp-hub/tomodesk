package localproxy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
)

const (
	defaultProxyPort          = 8317
	configFileName            = "local_proxy.json"
	defaultClaudeMessagesURL  = "https://api.anthropic.com/v1/messages"
	defaultCodexChatURL       = "https://api.openai.com/v1/chat/completions"
	defaultGoogleOpenAIChat   = "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions"
	defaultCooldownDuration   = 60 * time.Second
	maxProxyRequestBodyBytes  = 16 << 20
)

// AccountCandidate is a minimal in-memory snapshot supplied by accounts.Service.
type AccountCandidate struct {
	ID              string
	Platform        string
	Email           string
	Label           string
	Plan            string
	AccessToken     string
	AccountID       string
	QuotaStatus     string
	MinRemainingPct int
	Active          bool
}

// Upstreams configures upstream inference URLs (overridable in unit tests).
type Upstreams struct {
	ClaudeMessagesURL string
	CodexChatURL      string
	GoogleChatURL     string
}

// Deps isolates localproxy from concrete sibling packages.
type Deps struct {
	Enabled        func() bool
	DefaultPort    func() int
	ListAccounts   func(platform string) []AccountCandidate
	RefreshAccount func(ctx context.Context, accountID string) (string, error)
	HTTPClient     *http.Client
	Upstreams      Upstreams
}

// Config is persisted locally (0600) under AppDataDir/AppName/local_proxy.json.
type Config struct {
	Port      int    `json:"port"`
	Strategy  string `json:"strategy"` // "smart-quota" | "round-robin" | "sticky"
	PinnedID  string `json:"pinnedId,omitempty"`
	ClientKey string `json:"clientKey"`
	AutoStart bool   `json:"autoStart,omitempty"`
}

// PoolPlatformCount summarizes ready accounts per official platform.
type PoolPlatformCount struct {
	Platform string `json:"platform"`
	Ready    int    `json:"ready"`
	Cooling  int    `json:"cooling"`
}

// StatsSnapshot summarizes live proxy throughput, failover, and cache hit metrics.
type StatsSnapshot struct {
	TotalRequests   int64            `json:"totalRequests"`
	SuccessRequests int64            `json:"successRequests"`
	Failovers       int64            `json:"failovers"`
	AvgTTFTMs       int64            `json:"avgTtftMs"`
	PromptTokens    int64            `json:"promptTokens"`
	CachedTokens    int64            `json:"cachedTokens"`
	CacheHitPct     float64          `json:"cacheHitPct"`
	PerAccountCalls map[string]int64 `json:"perAccountCalls,omitempty"`
}

// StatusResponse is returned by GET /api/local-proxy/status and mutating endpoints.
type StatusResponse struct {
	OK        bool                `json:"ok"`
	Enabled   bool                `json:"enabled"`
	Running   bool                `json:"running"`
	Listen    string              `json:"listen"`
	Endpoint  string              `json:"endpoint"`
	Port      int                 `json:"port"`
	Strategy  string              `json:"strategy"`
	PinnedID  string              `json:"pinnedId,omitempty"`
	ClientKey string              `json:"clientKey,omitempty"`
	Pools     []PoolPlatformCount `json:"pools"`
	Stats     StatsSnapshot       `json:"stats"`
	Error     string              `json:"error,omitempty"`
}

// Service manages the loopback-only local subscription proxy server.
type Service struct {
	host *appctx.Host
	deps Deps

	mu       sync.Mutex
	cfg      Config
	cfgReady bool
	running  bool
	listen   string
	server   *http.Server
	ln       net.Listener

	cooldownMu sync.RWMutex
	cooldowns  map[string]time.Time

	rrCounter atomic.Uint64

	statsMu         sync.RWMutex
	totalRequests   int64
	successRequests int64
	failovers       int64
	totalTTFTMs     int64
	ttftSamples     int64
	promptTokens    int64
	cachedTokens    int64
	perAccountCalls map[string]int64
}

func NewService(host *appctx.Host, deps Deps) *Service {
	return &Service{
		host:            host,
		deps:            deps,
		cooldowns:       map[string]time.Time{},
		perAccountCalls: map[string]int64{},
	}
}

func (s *Service) isEnabled() bool {
	if s.deps.Enabled == nil {
		return false
	}
	return s.deps.Enabled()
}

func (s *Service) defaultPort() int {
	if s.deps.DefaultPort != nil {
		if p := s.deps.DefaultPort(); p >= 1024 && p <= 65535 {
			return p
		}
	}
	return defaultProxyPort
}

func (s *Service) upstreams() Upstreams {
	u := s.deps.Upstreams
	if strings.TrimSpace(u.ClaudeMessagesURL) == "" {
		u.ClaudeMessagesURL = defaultClaudeMessagesURL
	}
	if strings.TrimSpace(u.CodexChatURL) == "" {
		u.CodexChatURL = defaultCodexChatURL
	}
	if strings.TrimSpace(u.GoogleChatURL) == "" {
		u.GoogleChatURL = defaultGoogleOpenAIChat
	}
	return u
}

func (s *Service) httpClient() *http.Client {
	if s.deps.HTTPClient != nil {
		return s.deps.HTTPClient
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (s *Service) configPath() string {
	dir := ""
	name := "TomoDesk"
	if s.host != nil {
		if s.host.AppDataDir != nil {
			dir = strings.TrimSpace(s.host.AppDataDir())
		}
		if s.host.AppName != nil && strings.TrimSpace(s.host.AppName()) != "" {
			name = strings.TrimSpace(s.host.AppName())
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name, configFileName)
}

func generateLocalProxyKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "sk-tomo-local-" + hex.EncodeToString(b)
}

func normalizeStrategy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "round-robin":
		return "round-robin"
	case "sticky":
		return "sticky"
	default:
		return "smart-quota"
	}
}

func (s *Service) ensureConfigLocked() {
	if s.cfgReady {
		return
	}
	s.cfgReady = true
	s.cfg = Config{
		Port:      s.defaultPort(),
		Strategy:  "smart-quota",
		ClientKey: generateLocalProxyKey(),
	}
	p := s.configPath()
	if p == "" {
		return
	}
	if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 {
		var saved Config
		if json.Unmarshal(raw, &saved) == nil {
			if saved.Port >= 1024 && saved.Port <= 65535 {
				s.cfg.Port = saved.Port
			}
			s.cfg.Strategy = normalizeStrategy(saved.Strategy)
			s.cfg.PinnedID = strings.TrimSpace(saved.PinnedID)
			s.cfg.AutoStart = saved.AutoStart
			if strings.HasPrefix(strings.TrimSpace(saved.ClientKey), "sk-tomo-local-") {
				s.cfg.ClientKey = strings.TrimSpace(saved.ClientKey)
			}
		}
	}
	s.saveConfigLocked()
}

func (s *Service) saveConfigLocked() {
	p := s.configPath()
	if p == "" {
		return
	}
	if raw, err := json.MarshalIndent(s.cfg, "", "  "); err == nil {
		_ = fsutil.AtomicWriteFile(p, raw, 0o600)
	}
}

func (s *Service) emitLog(msg, level string) {
	if s.host != nil && s.host.EmitLog != nil {
		s.host.EmitLog(msg, level)
	}
}

// Start binds 127.0.0.1:<port> (or port 0 if explicitly passed via StartOnPort in tests).
func (s *Service) Start() error {
	if !s.isEnabled() {
		return errors.New("当前发行版未开放本地订阅代理模块")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureConfigLocked()
	if s.running {
		return nil
	}
	addr := fmt.Sprintf("127.0.0.1:%d", s.cfg.Port)
	return s.startLocked(addr)
}

// ResumeIfAutoStart restores the local gateway automatically on app startup if it was running before last exit.
func (s *Service) ResumeIfAutoStart() {
	if !s.isEnabled() {
		return
	}
	s.mu.Lock()
	s.ensureConfigLocked()
	shouldStart := s.cfg.AutoStart && !s.running
	s.mu.Unlock()
	if !shouldStart {
		return
	}
	go func() {
		if err := s.Start(); err != nil {
			s.emitLog("本地网关自动恢复失败: "+err.Error(), "warn")
		}
	}()
}

// StartOnAddr binds a specific loopback address (intended for tests using 127.0.0.1:0).
func (s *Service) StartOnAddr(addr string) error {
	if !s.isEnabled() {
		return errors.New("当前发行版未开放本地订阅代理模块")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || (host != "127.0.0.1" && host != "localhost") {
		return errors.New("本地代理仅允许绑定 127.0.0.1 环回地址")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureConfigLocked()
	if s.running {
		return nil
	}
	return s.startLocked(addr)
}

func (s *Service) startLocked(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败（端口可能被占用）: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           s.buildProxyHandler(),
		ReadHeaderTimeout: 15 * time.Second,
	}
	s.ln = ln
	s.server = srv
	s.listen = ln.Addr().String()
	s.running = true
	if !s.cfg.AutoStart {
		s.cfg.AutoStart = true
		s.saveConfigLocked()
	}

	go func(server *http.Server, listener net.Listener) {
		_ = server.Serve(listener)
	}(srv, ln)

	s.emitLog("本地订阅代理已启动: http://"+s.listen+"/v1", "ok")
	return nil
}

// Stop shuts down the local loopback server cleanly and releases the TCP port.
func (s *Service) Stop() error {
	s.mu.Lock()
	s.ensureConfigLocked()
	wasAuto := s.cfg.AutoStart
	s.cfg.AutoStart = false
	if wasAuto {
		s.saveConfigLocked()
	}
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	srv := s.server
	ln := s.ln
	s.running = false
	s.server = nil
	s.ln = nil
	s.listen = ""
	s.mu.Unlock()

	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	if ln != nil {
		_ = ln.Close()
	}
	s.emitLog("本地订阅代理已停止", "info")
	return nil
}

// Status builds a complete snapshot of configuration, pools, and live metrics.
func (s *Service) Status() StatusResponse {
	s.mu.Lock()
	s.ensureConfigLocked()
	cfg := s.cfg
	running := s.running
	listen := s.listen
	s.mu.Unlock()

	if listen == "" {
		listen = fmt.Sprintf("127.0.0.1:%d", cfg.Port)
	}
	return StatusResponse{
		OK:        true,
		Enabled:   s.isEnabled(),
		Running:   running,
		Listen:    listen,
		Endpoint:  "http://" + listen + "/v1",
		Port:      cfg.Port,
		Strategy:  cfg.Strategy,
		PinnedID:  cfg.PinnedID,
		ClientKey: cfg.ClientKey,
		Pools:     s.poolCounts(),
		Stats:     s.statsSnapshot(),
	}
}

func (s *Service) UpdateConfig(port int, strategy, pinnedID string) error {
	if !s.isEnabled() {
		return errors.New("当前发行版未开放本地订阅代理模块")
	}
	s.mu.Lock()
	s.ensureConfigLocked()
	portChanged := false
	if port >= 1024 && port <= 65535 && port != s.cfg.Port {
		s.cfg.Port = port
		portChanged = true
	}
	if strings.TrimSpace(strategy) != "" {
		s.cfg.Strategy = normalizeStrategy(strategy)
	}
	s.cfg.PinnedID = strings.TrimSpace(pinnedID)
	wasRunning := s.running
	s.saveConfigLocked()
	s.mu.Unlock()

	if wasRunning && portChanged {
		_ = s.Stop()
		return s.Start()
	}
	return nil
}

func (s *Service) RegenerateKey() (string, error) {
	if !s.isEnabled() {
		return "", errors.New("当前发行版未开放本地订阅代理模块")
	}
	s.mu.Lock()
	s.ensureConfigLocked()
	s.cfg.ClientKey = generateLocalProxyKey()
	key := s.cfg.ClientKey
	s.saveConfigLocked()
	s.mu.Unlock()
	return key, nil
}

func (s *Service) writeDisabled(w http.ResponseWriter) {
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      false,
		"enabled": false,
		"error":   "当前发行版未开放本地订阅代理模块",
	})
}

func (s *Service) HandleStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if !s.isEnabled() {
		s.writeDisabled(w)
		return
	}
	_ = json.NewEncoder(w).Encode(s.Status())
}

func (s *Service) HandleStart(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if !s.isEnabled() {
		s.writeDisabled(w)
		return
	}
	if err := s.Start(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		st := s.Status()
		st.OK = false
		st.Error = err.Error()
		_ = json.NewEncoder(w).Encode(st)
		return
	}
	_ = json.NewEncoder(w).Encode(s.Status())
}

func (s *Service) HandleStop(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if !s.isEnabled() {
		s.writeDisabled(w)
		return
	}
	_ = s.Stop()
	_ = json.NewEncoder(w).Encode(s.Status())
}

func (s *Service) HandleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if !s.isEnabled() {
		s.writeDisabled(w)
		return
	}
	var req struct {
		Port     int    `json:"port"`
		Strategy string `json:"strategy"`
		PinnedID string `json:"pinnedId"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	if err := s.UpdateConfig(req.Port, req.Strategy, req.PinnedID); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(s.Status())
}

func (s *Service) HandleRegenerateKey(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if !s.isEnabled() {
		s.writeDisabled(w)
		return
	}
	if _, err := s.RegenerateKey(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(s.Status())
}
