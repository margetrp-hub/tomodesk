package addons

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

const mcpRegistryFileName = "mcp_registry.json"

type mcpRegistryFile struct {
	Version int                         `json:"version"`
	Servers map[string]mcpRegistryEntry `json:"servers"`
}

type mcpRegistryEntry struct {
	Name               string            `json:"name"`
	Transport          string            `json:"transport"`
	Command            string            `json:"command,omitempty"`
	Args               []string          `json:"args,omitempty"`
	URL                string            `json:"url,omitempty"`
	EnvPlain           map[string]string `json:"envPlain,omitempty"`
	EnvEnc             string            `json:"envEnc,omitempty"`
	LastEnabledClients []string          `json:"lastEnabledClients,omitempty"`
	UpdatedAt          int64             `json:"updatedAt"`
}

type mcpRegistryRecord struct {
	Spec               MCPServerSpec
	LastEnabledClients []string
	UpdatedAt          int64
}

func mcpRegistryPath() string {
	if host != nil && host.AppDataDir != nil {
		if dir := strings.TrimSpace(host.AppDataDir()); dir != "" {
			return filepath.Join(dir, mcpRegistryFileName)
		}
	}
	app := "TomoDesk"
	if host != nil && host.AppName != nil && strings.TrimSpace(host.AppName()) != "" {
		app = strings.TrimSpace(host.AppName())
	}
	return filepath.Join(sysutil.AppDataDir(), app, mcpRegistryFileName)
}

func loadMCPRegistry() map[string]mcpRegistryRecord {
	out := map[string]mcpRegistryRecord{}
	p := mcpRegistryPath()
	if !fsutil.Exists(p) {
		return out
	}
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 {
		return out
	}
	var doc mcpRegistryFile
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Servers) == 0 {
		return out
	}
	for name, entry := range doc.Servers {
		n := strings.TrimSpace(name)
		if n == "" {
			n = strings.TrimSpace(entry.Name)
		}
		if n == "" {
			continue
		}
		env := decodeRegistryEnv(entry)
		out[n] = mcpRegistryRecord{
			Spec: MCPServerSpec{
				Name:      n,
				Transport: strings.TrimSpace(entry.Transport),
				Command:   entry.Command,
				Args:      append([]string(nil), entry.Args...),
				URL:       entry.URL,
				Env:       env,
				Enabled:   true,
			},
			LastEnabledClients: normalizeMCPClientList(entry.LastEnabledClients),
			UpdatedAt:          entry.UpdatedAt,
		}
	}
	return out
}

func saveMCPRegistry(records map[string]mcpRegistryRecord) error {
	p := mcpRegistryPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	doc := mcpRegistryFile{
		Version: 1,
		Servers: make(map[string]mcpRegistryEntry, len(records)),
	}
	for name, rec := range records {
		n := strings.TrimSpace(name)
		if n == "" {
			continue
		}
		plainEnv, encEnv := encodeRegistryEnv(rec.Spec.Env)
		ts := rec.UpdatedAt
		if ts <= 0 {
			ts = time.Now().Unix()
		}
		doc.Servers[n] = mcpRegistryEntry{
			Name:               n,
			Transport:          strings.TrimSpace(rec.Spec.Transport),
			Command:            rec.Spec.Command,
			Args:               append([]string(nil), rec.Spec.Args...),
			URL:                rec.Spec.URL,
			EnvPlain:           plainEnv,
			EnvEnc:             encEnv,
			LastEnabledClients: normalizeMCPClientList(rec.LastEnabledClients),
			UpdatedAt:          ts,
		}
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(p, raw, 0o600)
}

func encodeRegistryEnv(env map[string]string) (map[string]string, string) {
	if len(env) == 0 {
		return nil, ""
	}
	plain := map[string]string{}
	secrets := map[string]string{}
	for k, v := range env {
		if isMCPSecretEnvKey(k) {
			secrets[k] = v
		} else {
			plain[k] = v
		}
	}
	if len(plain) == 0 {
		plain = nil
	}
	if len(secrets) == 0 {
		return plain, ""
	}
	if host != nil && host.Protect != nil {
		if b, err := json.Marshal(secrets); err == nil {
			if enc, perr := host.Protect(b); perr == nil && enc != "" {
				return plain, enc
			}
		}
	}
	// Never persist secret env values in plaintext if host.Protect is unavailable.
	return plain, ""
}

func decodeRegistryEnv(entry mcpRegistryEntry) map[string]string {
	var out map[string]string
	if len(entry.EnvPlain) > 0 {
		out = make(map[string]string, len(entry.EnvPlain))
		for k, v := range entry.EnvPlain {
			out[k] = v
		}
	}
	if strings.TrimSpace(entry.EnvEnc) != "" && host != nil && host.Unprotect != nil {
		if plainBytes, err := host.Unprotect(entry.EnvEnc); err == nil && len(plainBytes) > 0 {
			var secrets map[string]string
			if json.Unmarshal(plainBytes, &secrets) == nil {
				if out == nil {
					out = make(map[string]string, len(secrets))
				}
				for k, v := range secrets {
					out[k] = v
				}
			}
		}
	}
	return out
}

func normalizeMCPClientList(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		cid := strings.ToLower(strings.TrimSpace(raw))
		if !IsValidMCPClientID(cid) || seen[cid] {
			continue
		}
		seen[cid] = true
		out = append(out, cid)
	}
	if len(out) == 0 {
		return nil
	}
	orderIdx := make(map[string]int, len(MCPClientOrder))
	for i, cid := range MCPClientOrder {
		orderIdx[cid] = i
	}
	sort.Slice(out, func(i, j int) bool {
		return orderIdx[out[i]] < orderIdx[out[j]]
	})
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func mergeMCPEnv(base, overlay map[string]string) map[string]string {
	if len(base) == 0 && len(overlay) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(overlay))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range overlay {
		out[k] = v
	}
	return out
}

func mcpRegistryRecordEqual(a, b mcpRegistryRecord) bool {
	if a.Spec.Name != b.Spec.Name ||
		a.Spec.Transport != b.Spec.Transport ||
		a.Spec.Command != b.Spec.Command ||
		a.Spec.URL != b.Spec.URL {
		return false
	}
	if !reflect.DeepEqual(a.Spec.Args, b.Spec.Args) {
		return false
	}
	if !reflect.DeepEqual(a.Spec.Env, b.Spec.Env) {
		return false
	}
	return reflect.DeepEqual(a.LastEnabledClients, b.LastEnabledClients)
}
