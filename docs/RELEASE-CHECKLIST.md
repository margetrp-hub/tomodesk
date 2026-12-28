# 发版准备清单：tomodesk 新版 + OHLAO 助手跟进

> 适用范围：tomodesk PR #1（DSH NEXT 第 19 端 + 预构建 web/dist + sync-skill 降级修复）
> 与 ohlao-assistant PR #1（发布链修复）合并发版的完整顺序。
> 原则：每步先验证再前进；哈希只能来自真实产物，禁止手填；merge/tag/release/上传由仓库所有者亲自执行。

## 0. 版本号建议

| 仓库 | 当前 | 建议 | 依据 |
| --- | --- | --- | --- |
| tomodesk | v1.4.0 | **v1.5.0**（minor） | 新增第 19 端客户端接入（新功能）、预构建 dist 入仓改变下游消费方式、sync-skill 缺失时行为由 500 改为 409 降级；无破坏性 API 变更，不够 major，也超出 patch 的纯修复范围 |
| ohlao-assistant | edition.go 已写 3.9.0，分发清单停在 3.5.2 | **保持 3.9.0**，只回填清单 | 3.9.0 尚未正式分发（清单仍 3.5.2）；发版前先查 `https://craft.ohlaoai.com/updates/assistant/latest.json` 确认线上版本，若 3.9.0 已外发则改升 3.10.0 并同步改 `editions/ohlao/edition.go` |

tomodesk 发版时同步把 `editions/oss/edition.go` 的 `Version` 改为 `1.5.0`（含注释里的 ldflags 示例）。

## 1. 合并前（可由 Muse 代劳，等所有者点头）

- [ ] tomodesk PR #1 全量测试对比：`go vet ./...`、`go test ./...`，与改前失败清单逐项对账（runtime 包有既有失败，见 PR 说明，不得新增）
- [ ] 前端：`npm --prefix frontend run check:layers && npm --prefix frontend run typecheck && npm --prefix frontend run build`，重建后 `git status --porcelain -- web/dist` 为空
- [ ] ohlao-assistant 内置技能文案更新：`editions/ohlao/assets/addons/skills/ohlao-gateway/SKILL.md` 仍写「18-client / 23 catalog items」，改 19 端 / 24 项
- [ ] DSH NEXT 真机联调（另线进行）：真实 DSH NEXT 桌面端写入 OHLAO 供应商后能拉模型、能发请求、restore 后无损
- [ ] Win/Mac GUI 冒烟：Windows 双击启动、托盘、WebView2 渲染；macOS 未签名包右键打开（无 Apple 证书，先未签名预览）

## 2. CI 新鲜度守卫手动入仓（必须所有者亲自做）

GitHub App 无 workflows 权限，守卫片段无法由 Muse 推送。所有者在 GitHub 网页编辑
`.github/workflows/ci.yml`，在前端构建步骤（`npm --prefix frontend run build`）之后插入：

```yaml
      - name: Verify committed web/dist is fresh
        run: |
          if [ -n "$(git status --porcelain -- web/dist)" ]; then
            echo "::error::web/dist 已过期：请本地运行 npm --prefix frontend run build 后提交更新的 web/dist"
            git status --porcelain -- web/dist
            exit 1
          fi
          test -f web/dist/index.html
```

该片段已在本地等价实跑验证：dist 新鲜时退出 0，人为改动 dist 后退出 1 并报过期。
入仓后等 CI 在 PR #1 上跑绿再合并。回滚：删掉该 step 即可，不影响产物。

## 3. tomodesk 合并与发版（必须所有者亲自做）

1. [ ] 合并 PR #1 到 main（squash 或 merge 均可，保留提交信息里的功能说明）
2. [ ] main 上改 `editions/oss/edition.go` Version → 1.5.0，单独提交 `chore(release): v1.5.0`
3. [ ] 打 tag `v1.5.0` 并推送；确认 Go module 代理能拉到：
   `GOPROXY=https://proxy.golang.org go list -m github.com/margetrp-hub/tomodesk@v1.5.0`
4. [ ] （可选）GitHub Release 附变更说明：19 端、预构建 dist、sync-skill 降级
- 回滚点：tag 未被下游引用前可删 tag 重打；一旦 ohlao-assistant 依赖 v1.5.0，只许发 v1.5.1 修复，不许移动 tag。

## 4. ohlao-assistant 跟进（改代码可代劳，合并所有者亲自）

1. [ ] `go.mod`：`require github.com/margetrp-hub/tomodesk v1.5.0`，删除 `replace => ../tomodesk` 及相关注释，`go mod tidy`
2. [ ] `build.ps1`：同级 clone 强制可放宽——无 `../tomodesk/frontend` 时改为校验 module 内 `web/dist/index.html` 存在（embed 守卫保留）；有同级 clone 时仍优先本地构建前端
3. [ ] 干净目录验证（无同级 tomodesk）：`go build ./cmd/ohlao` 后 `--preview-serve` 返回真实 index（HTTP 200），`--version` 显示目标版本
4. [ ] 合并 ohlao-assistant PR #1
- 回滚点：合并前随时可弃分支；合并后若 module 拉取异常，临时恢复 replace 指向本地 tomodesk 构建。

## 5. 正式构建与分发清单回填（构建可代劳，上传所有者亲自）

1. [ ] 全目标构建打包：`powershell -NoProfile -ExecutionPolicy Bypass -File .\build.ps1 -Target all -Package`
   （Linux 上已用 pwsh 7.4.6 实跑 `-ManifestsOnly` 与 `-Target linux -Package` 通过；
   Windows 目标与 shim 的 `-H=windowsgui` 链接在 Linux 交叉编译可完成，但产物需在 Windows 真机启动验证）
2. [ ] 校验清单：`python .\packaging\update-manifests.py --verify`，确认 winget/scoop/homebrew 四类清单版本与哈希均为新版真实产物
3. [ ] 上传 `dist/` 产物 + `SHA256SUMS.txt` 到 craft 分发源 `https://craft.ohlaoai.com/media/releases/assistant/`
4. [ ] 更新 `https://craft.ohlaoai.com/updates/assistant/latest.json` 指向新版（自动热更与 scoop/homebrew checkver 依赖它）
5. [ ] 上传后抽验：下载 win-x64 zip 与 SHA256SUMS.txt 比对哈希；`scripts/install.ps1` / `install.sh` 各跑一次干净安装
- 回滚点：latest.json 指回旧版即停止热更推送；已上传的版本化产物保留不删（清单哈希引用它们）。

## 6. 未验证项与验收方法

| 项 | 状态 | 验收方法 |
| --- | --- | --- |
| DSH NEXT 真机联调 | 另线实测中 | 真实桌面端：接入 → 拉模型 → 发请求 → restore 无损 |
| Windows GUI | 未验 | 真机双击 `OHLAO 助手.exe`：窗口、托盘、19 端列表、sync-skill 分发到已装客户端 |
| macOS GUI | 未验 | 未签名包右键打开；Gatekeeper 提示符合预期即通过（无证书阶段） |
| CI 守卫实际运行 | 本地等价验证通过 | 守卫入仓后看 PR #1 的 CI 是否绿；故意改一行前端源码不重建 dist，CI 应红 |
| build.ps1 Windows PowerShell 5.1 | Linux pwsh 7.4.6 已实跑关键路径 | Windows 上 `powershell -File .\build.ps1 -Target all -Package` 全量跑一次（注意 5.1 默认编码与脚本内中文文件名的兼容） |
