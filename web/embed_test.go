package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// 预构建 dist 入仓后，Go module 下游无需同级 clone 构建前端即可 embed 真实 UI。
// 本测试守卫 embed 非空且 index 引用的 assets 真实存在，防空 UI 包回归。
func TestDistEmbedNonEmpty(t *testing.T) {
	index, err := fs.ReadFile(DistFS, "dist/index.html")
	if err != nil {
		t.Fatalf("dist/index.html missing from embed (预构建 dist 未入仓?): %v", err)
	}
	html := string(index)
	if !strings.Contains(html, `id="root"`) {
		t.Fatalf("dist/index.html does not look like the real frontend entry")
	}
	refs := regexp.MustCompile(`(?:src|href)="\./(assets/[^"]+)"`).FindAllStringSubmatch(html, -1)
	if len(refs) == 0 {
		t.Fatalf("dist/index.html references no assets:\n%s", html)
	}
	for _, ref := range refs {
		info, err := fs.Stat(DistFS, "dist/"+ref[1])
		if err != nil {
			t.Fatalf("referenced asset %s missing from embed: %v", ref[1], err)
		}
		if info.Size() == 0 {
			t.Fatalf("referenced asset %s is empty", ref[1])
		}
	}
}
