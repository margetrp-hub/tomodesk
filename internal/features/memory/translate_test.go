package memory

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

func TestHandleMemoryVaultTranslateOpenAIAndModelDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]string{
					{"id": "text-embedding-3-small"},
					{"id": "gpt-4o-mini"},
				},
			})
		case "/v1/chat/completions":
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": req.Model,
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"content": translateTitleMarker + "\nSub2API 生产切换门禁\n" + translateBodyMarker + "\n## 步骤\n1. 构建镜像并检查 `/health`。",
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	prevClient := translateHTTPClient
	translateHTTPClient = srv.Client()
	defer func() { translateHTTPClient = prevClient }()

	Configure(&appctx.Host{}, Deps{
		ResolveTranslateCredentials: func() []TranslateCredential {
			return []TranslateCredential{
				{BaseURL: srv.URL, APIKey: "sk-test-demo", Protocol: "openai", Model: ""},
			}
		},
	})

	payload, _ := json.Marshal(map[string]any{
		"title":      "Sub2API Production Cutover Gate",
		"content":    "## Procedure\n1. Build image and check `/health`.",
		"targetLang": "zh-CN",
	})
	rec := httptest.NewRecorder()
	HandleMemoryVaultTranslate(rec, httptest.NewRequest(http.MethodPost, "/api/memory/vault/translate", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK      bool   `json:"ok"`
		Title   string `json:"title"`
		Content string `json:"content"`
		Model   string `json:"model"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.OK || resp.Title != "Sub2API 生产切换门禁" || !strings.Contains(resp.Content, "`/health`") || resp.Model != "gpt-4o-mini" {
		t.Fatalf("unexpected translate response: %+v", resp)
	}
}

func TestHandleMemoryVaultTranslateNoCredentials(t *testing.T) {
	Configure(&appctx.Host{}, Deps{
		ResolveTranslateCredentials: func() []TranslateCredential { return nil },
	})
	payload, _ := json.Marshal(map[string]any{"title": "Test", "content": "Hello"})
	rec := httptest.NewRecorder()
	HandleMemoryVaultTranslate(rec, httptest.NewRequest(http.MethodPost, "/api/memory/vault/translate", bytes.NewReader(payload)))
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 when no credentials, got %d body=%s", rec.Code, rec.Body.String())
	}
}
