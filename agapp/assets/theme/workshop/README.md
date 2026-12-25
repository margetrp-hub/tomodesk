# Antigravity Craft Studio — 创意工坊 (Workshop) 投稿指南

欢迎向社区分享你创作的 **皮肤主题 (Theme)**、**桌面看板娘 (Mascot)**、**开机动画 (Splash)**、**工作区壁纸 (Background)** 与 **开源字体配置 (Font)**！

## 标准作品包格式 (`.craft-pack.json`)

你可以直接在 Antigravity 的 **「✦ Craft 实验室 → 创意工坊 → 打包分享」** 一键生成 `.craft-pack.json`，或按以下结构手动编写：

```json
{
  "schemaVersion": 1,
  "id": "my-awesome-theme",
  "kind": "theme",
  "name": "我的定制主题",
  "author": "YourGitHubHandle",
  "version": "1.0.0",
  "mode": "dark",
  "summary": "一句话介绍配色思路与适用场景",
  "tags": ["暗色", "极客"],
  "swatches": ["#121418", "#1C2028", "#38BDF8"],
  "theme": {
    "mode": "dark",
    "vars": {
      "--background": "#121418",
      "--foreground": "#F1F5F9",
      "--card": "#1C2028",
      "--sidebar": "#0E1014",
      "--border": "rgba(255, 255, 255, 0.12)",
      "--primary": "#38BDF8"
    },
    "customCss": ""
  }
}
```

## 社区投稿与收录流程

1. 在 Craft 实验室里完成你的主题、看板娘或开机动画调试，导出 `.craft-pack.json`（或附带原创/MIT/CC0/OFL 授权素材链接）；
2. 向本仓库提交 Pull Request（将条目追加至 `workshop/workshop-index.json`）或在 Issues 中使用「创意工坊投稿」提交；
3. 合并后，全球所有安装 Craft Studio 的用户均可在「创意工坊」中一键发现并安装你的作品！

## 开源与合规须知

- 严禁在主题 CSS/JSON 中夹带外链脚本、追踪像素或恶意代码（客户端仅解析白名单 CSS 变量与安全样式规则）；
- 字体须为 OFL / Apache-2.0 / MIT 等允许再分发的开源字体，图片/视频须为原创或已授权素材。
