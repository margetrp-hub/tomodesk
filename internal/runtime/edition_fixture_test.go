package runtime

import (
	"bytes"
	"compress/gzip"
	"testing"
	"testing/fstest"

	"github.com/ohlao/tomodesk/pkg/edition"
)

// applyVendorEditionForTest 注入厂商版（OHLAO）形态的 edition 配置，供断言
// 厂商行为的测试使用。开源版默认 edition 是厂商中立的（无官方站点、无内置
// addon 目录、默认 endpoint 为空）；这些测试验证的是厂商版注入后的行为，
// 应显式注入夹具，而不是把厂商默认值塞回开源版。测试结束恢复原 edition。
// lsPathForTest / origLSPathForTest 按当前平台推导 Antigravity language_server 路径
// （Windows 带 .exe，Unix 无后缀），避免测试写死 Windows 文件名。
func lsPathForTest(dir string) string {
	_, ls, _ := antigravityLSPaths(dir)
	return ls
}

func origLSPathForTest(dir string) string {
	_, _, orig := antigravityLSPaths(dir)
	return orig
}

func applyVendorEditionForTest(t *testing.T) {
	t.Helper()
	restore := edition.Config{
		ID:                      editionID,
		Version:                 version,
		AppName:                 appName,
		WindowTitle:             windowTitle,
		DisplayBrandName:        displayBrandName,
		CLIBinaryName:           cliBinaryName,
		DeepLinkScheme:          deepLinkScheme,
		ShortcutName:            shortcutName,
		KeychainService:         keychainService,
		SingleInstanceMutexName: singleInstanceMutexName,
		DefaultEndpoint:         defaultEndpoint,
		DefaultRegisterURL:      defaultRegisterURL,
		DefaultWorkshopOrigin:   defaultWorkshopOrigin,
		DefaultWorkshopIndexURL: defaultWorkshopIndexURL,
		DefaultThemeUpdateURL:   defaultThemeUpdateURL,
		DefaultAppUpdateURL:     defaultAssistantUpdateURL,
		DefaultHomeURL:          defaultHomeURL,
		DefaultRepoURL:          defaultRepoURL,
		Sponsor: edition.SponsorConfig{
			Enabled:  editionSponsorEnabled,
			Name:     editionSponsorName,
			URL:      editionSponsorURL,
			Endpoint: editionSponsorEndpoint,
		},
		HasEmbeddedShim:      editionHasEmbeddedShim,
		LockOfficialSite:     editionLockOfficialSite,
		LocalProxy: edition.LocalProxyConfig{
			Enabled:     editionLocalProxyEnabled,
			DefaultPort: editionLocalProxyPort,
		},
		DefaultConfigJSON:    append([]byte(nil), defaultConfigJSON...),
		OfficialAccountSites: append([]string(nil), editionOfficialAccountSites...),
		ShimGz:               append([]byte(nil), shimGz...),
		AddonsFS:             addonsFS,
		UIFS:                 activeEditionUIFS,
	}
	for _, p := range addonCatalog {
		pack := edition.AddonPack{ID: p.ID, Name: p.Name, Badge: p.Badge, Desc: p.Desc, Kind: p.Kind, NeedsNode: p.NeedsNode}
		for _, it := range p.Items {
			pack.Items = append(pack.Items, edition.AddonItemSpec{Kind: it.Kind, Name: it.Name, CheckFile: it.CheckFile})
		}
		restore.AddonCatalog = append(restore.AddonCatalog, pack)
	}
	t.Cleanup(func() { ApplyEdition(restore) })

	skill := func(name string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("# " + name + "\n\n测试夹具技能。\n")}
	}
	addons := fstest.MapFS{
		"assets/addons/skills/ohlao-gateway/SKILL.md":   skill("ohlao-gateway"),
		"assets/addons/skills/refero-design/SKILL.md":   skill("refero-design"),
		"assets/addons/skills/frontend-design/SKILL.md": skill("frontend-design"),
		"assets/addons/skills/ui-ux-pro-max/SKILL.md":   skill("ui-ux-pro-max"),
		"assets/addons/skills/lucian-uxui/SKILL.md":     skill("lucian-uxui"),
		"assets/addons/skills/playwright/SKILL.md":      skill("playwright"),
		"assets/addons/skills/find-skills/SKILL.md":     skill("find-skills"),
		"assets/addons/plugins/chrome-devtools-plugin/plugin.json": {
			Data: []byte(`{"name":"chrome-devtools-plugin","version":"1.0.0"}`),
		},
	}
	for _, name := range []string{"chrome-devtools", "cdp-network", "cdp-performance", "cdp-console", "cdp-screenshot", "cdp-a11y"} {
		addons["assets/addons/plugins/chrome-devtools-plugin/skills/"+name+"/SKILL.md"] = skill(name)
	}

	var shimBuf bytes.Buffer
	gz := gzip.NewWriter(&shimBuf)
	_, _ = gz.Write([]byte("fake-vendor-shim-binary"))
	_ = gz.Close()

	ApplyEdition(edition.Config{
		ID:                      "ohlao-test",
		Version:                 version,
		AppName:                 appName,
		WindowTitle:             windowTitle,
		DisplayBrandName:        displayBrandName,
		CLIBinaryName:           cliBinaryName,
		DeepLinkScheme:          "ohlao", // 厂商 edition 示例：scheme 由 edition 决定
		ShortcutName:            shortcutName,
		KeychainService:         keychainService,
		SingleInstanceMutexName: singleInstanceMutexName,
		DefaultEndpoint:         "https://api.ohlaoai.com",
		DefaultRegisterURL:      "https://ohlaoai.com/",
		DefaultWorkshopOrigin:   "https://craft.ohlaoai.com",
		DefaultWorkshopIndexURL: "https://craft.ohlaoai.com/workshop-index.json",
		DefaultThemeUpdateURL:   "https://craft.ohlaoai.com/updates/theme/latest.json",
		DefaultAppUpdateURL:     "https://craft.ohlaoai.com/updates/assistant/latest.json",
		DefaultHomeURL:          "https://ohlaoai.com",
		DefaultRepoURL:          defaultRepoURL,
		HasEmbeddedShim:         true,
		LockOfficialSite:        true,
		ShimGz:                  shimBuf.Bytes(),
		DefaultConfigJSON: []byte(`{
  "endpoint": "https://api.ohlaoai.com",
  "endpoints": ["https://api.ohlaoai.com", "https://cn.ohlaoai.com", "https://ohlaoai.com"],
  "registerUrl": "https://ohlaoai.com/",
  "registerUrls": ["https://ohlaoai.com/", "https://cn.ohlaoai.com/"],
  "downloadUrl": "",
  "feedUrl": ""
}`),
		OfficialAccountSites: []string{"https://ohlaoai.com", "https://cn.ohlaoai.com"},
		AddonsFS:             addons,
		AddonCatalog: []edition.AddonPack{
			{
				ID: "ohlao-gateway-skill", Name: "OHLAO 网关自查技能（官方）", Kind: "skill",
				Items: []edition.AddonItemSpec{{Kind: "skill", Name: "ohlao-gateway", CheckFile: "SKILL.md"}},
			},
			{
				ID: "chrome-devtools", Name: "Chrome DevTools 调试", Kind: "plugin", NeedsNode: true,
				Items: []edition.AddonItemSpec{{Kind: "plugin", Name: "chrome-devtools-plugin", CheckFile: "plugin.json"}},
			},
			{
				ID: "ui-design", Name: "UI 反塑料感设计包", Kind: "skill",
				Items: []edition.AddonItemSpec{
					{Kind: "skill", Name: "refero-design", CheckFile: "SKILL.md"},
					{Kind: "skill", Name: "frontend-design", CheckFile: "SKILL.md"},
					{Kind: "skill", Name: "ui-ux-pro-max", CheckFile: "SKILL.md"},
					{Kind: "skill", Name: "lucian-uxui", CheckFile: "SKILL.md"},
				},
			},
			{
				ID: "browser-tools", Name: "Playwright 与技能发现", Kind: "skill",
				Items: []edition.AddonItemSpec{
					{Kind: "skill", Name: "playwright", CheckFile: "SKILL.md"},
					{Kind: "skill", Name: "find-skills", CheckFile: "SKILL.md"},
				},
			},
		},
	})
}
