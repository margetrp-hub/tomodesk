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
2026-12-28 已查线上 `latest.json`：仍为 **3.5.2**（2026-12-25 发布），3.9.0 未外发，保持 3.9.0 成立。

## 1. 合并前（可由 Muse 代劳，等所有者点头）

- [x] tomodesk PR #1 全量测试（2026-12-28）：`go vet ./...` 通过，`go test ./...` **全仓 0 失败**。runtime 17 个既有失败已逐个判定清零：真 bug 2 处（Windows 路径在非 Windows 上未识别为桌面 GUI 路径；显式 mascotEnabled=false 被继承的 petType=3d 覆盖）、厂商 edition 假设 8 处改注入测试夹具、平台路径假设 6 处改平台感知。未删测试、未把厂商行为塞回开源版
- [x] 前端（2026-12-28）：check:layers / typecheck / build 全过，重建后 web/dist 内容与已提交一致。注意 esbuild 资产文件名 [hash] 与构建目录路径相关（内容逐字节相同、哈希名不同，已实测），CI 新鲜度守卫必须用 §2 的归一化比对，不能用 git status 直接判
- [x] ohlao-assistant 文案（2026-12-28）：内置 SKILL.md 与 package-zips.py 客户说明的 18 端/23 项已改 19 端/24 项（名单补 DSH NEXT 等），并加 edition 守卫测试防再漂移，已推 ohlao-assistant PR #1 分支
- [x] DSH NEXT 真机联调（2026-12-28 本机完成）：桌面端 v2.0.29-next + 同版 dsh CLI + 本地 mock，请求链全通；联调发现配置落点错误（settings.yaml 桌面端不导入）已修为 home 级 cordis.patch.yml + 新版凭据格式并复验（apply 幂等、桌面启动不改写、restore 逐字节无损）。仍未验：GUI 内手动发消息、真实 OHLAO 上游（请求体 max_completion_tokens 上游 sub2api 代码已确认接受并转换，无需 compat 开关）、Win/Mac
- [ ] Win/Mac GUI 冒烟：Windows 双击启动、托盘、WebView2 渲染；macOS 未签名包右键打开（无 Apple 证书，先未签名预览）

## 2. CI 新鲜度守卫手动入仓（必须所有者亲自做）

GitHub App 无 workflows 权限，守卫片段无法由 Muse 推送。所有者在 GitHub 网页编辑
`.github/workflows/ci.yml`，在前端构建步骤（`npm --prefix frontend run build`）之后插入：

```yaml
      - name: Verify committed web/dist is fresh
        run: |
          python3 - <<'PY'
          #!/usr/bin/env python3
          """Verify committed web/dist matches a fresh frontend build.

          esbuild's [hash] in asset filenames is path-dependent: identical content
          built in a different directory gets a different hash suffix (verified
          2026-12-28: same bytes, main-OTIGNFNR.js vs main-32S55CZW.js). A plain
          `git status --porcelain -- web/dist` freshness guard therefore false-positives
          in CI. This guard compares normalized names + content hashes instead:
          asset filenames have their -HASH suffix stripped and index.html asset
          references are normalized the same way before hashing.
          """
          import hashlib
          import pathlib
          import re
          import subprocess
          import sys

          HASH_SUFFIX = re.compile(r"-[A-Z0-9]{8}(?=\.)")
          HASH_REF = re.compile(r"(-)[A-Z0-9]{8}(\.)")


          def normalize_name(name: str) -> str:
              return HASH_SUFFIX.sub("", name)


          def content_key(name: str, data: bytes) -> str:
              if name.endswith("index.html"):
                  data = HASH_REF.sub(r"\1HASH\2", data.decode("utf-8")).encode("utf-8")
              return hashlib.sha256(data).hexdigest()


          def committed_dist() -> dict:
              out = subprocess.run(
                  ["git", "ls-tree", "-r", "--name-only", "HEAD", "web/dist"],
                  capture_output=True, text=True, check=True,
              ).stdout.splitlines()
              result = {}
              for path in out:
                  if path.endswith(".gitkeep"):
                      continue
                  data = subprocess.run(
                      ["git", "show", f"HEAD:{path}"], capture_output=True, check=True
                  ).stdout
                  result[normalize_name(path)] = content_key(path, data)
              return result


          def built_dist(root: pathlib.Path) -> dict:
              result = {}
              for p in sorted(root.rglob("*")):
                  if p.is_file() and p.name != ".gitkeep":
                      rel = "web/dist/" + p.relative_to(root).as_posix()
                      result[normalize_name(rel)] = content_key(rel, p.read_bytes())
              return result


          def main() -> int:
              root = pathlib.Path("web/dist")
              if not (root / "index.html").exists():
                  print("::error::web/dist/index.html missing after frontend build")
                  return 1
              committed = committed_dist()
              built = built_dist(root)
              if committed == built:
                  print("web/dist is fresh (normalized content match)")
                  return 0
              print("::error::web/dist 已过期：请本地运行 npm --prefix frontend run build 后提交更新的 web/dist")
              for key in sorted(set(committed) | set(built)):
                  if committed.get(key) != built.get(key):
                      print(f"  differs: {key}")
              return 1


          if __name__ == "__main__":
              sys.exit(main())
          PY
```

该守卫已在本地实跑验证：跨目录重建（资产哈希名不同、内容相同）判定新鲜，人为篡改内容判定过期。原先拟用的 `git status --porcelain -- web/dist` 版本会因 esbuild [hash] 路径相关而在 CI 误报，勿用。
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
3. [x] 干净目录预演（2026-12-28 本机）：go.mod 改 require v1.5.0、replace 指向本地新版 tomodesk 模拟发版后 module 消费，`go build ./cmd/ohlao` 成功，`--version` 显示 ohlao 3.9.0，help 显示「全面诊断 19 端」，`--preview-serve` 返回真实 index（HTTP 200）。正式执行仍等 tomodesk tag 后去掉 replace
4. [ ] 合并 ohlao-assistant PR #1
- 回滚点：合并前随时可弃分支；合并后若 module 拉取异常，临时恢复 replace 指向本地 tomodesk 构建。

## 5. 正式构建与分发清单回填（构建可代劳，上传所有者亲自）

1. [x] 全目标构建打包预演（2026-12-28 本机 pwsh）：`build.ps1 -Target all -Package` 全过——Win/macOS 双架构/Linux 双架构产物、三 ZIP、SHA256SUMS、四类清单自动刷新到 v3.9.0，`update-manifests.py --verify` 通过，ZIP 内使用说明为 19 款/24 项。预演产物与哈希不提交、不上传；正式构建在 merge/tag 后重跑。原命令：`powershell -NoProfile -ExecutionPolicy Bypass -File .\build.ps1 -Target all -Package`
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
| DSH NEXT 真机联调 | 本机已验（Linux 桌面端+CLI+mock） | 剩余：GUI 手动发消息、真实上游 Key 一步验（设置→模型见 OHLAO → 新会话发「你好」）、Win/Mac 桌面端 |
| Windows GUI | 未验 | 真机双击 `OHLAO 助手.exe`：窗口、托盘、19 端列表、sync-skill 分发到已装客户端 |
| macOS GUI | 未验 | 未签名包右键打开；Gatekeeper 提示符合预期即通过（无证书阶段） |
| CI 守卫实际运行 | 本地验证通过（归一化守卫，见 §2） | 守卫入仓后看 PR #1 的 CI 是否绿；故意改一行前端源码不重建 dist，CI 应红 |
| build.ps1 Windows PowerShell 5.1 | Linux pwsh 7.4.6 已实跑关键路径 | Windows 上 `powershell -File .\build.ps1 -Target all -Package` 全量跑一次（注意 5.1 默认编码与脚本内中文文件名的兼容） |

## 7. Tauri 2 + Rust 壳阶段 1（与现 Go 壳并行，2026-12-28）

- 核心 sidecar 模式：tomodesk PR #2（`feat/sidecar-mode-20261228`，stacked on PR #1，先合 #1 再 retarget main）：`--sidecar-serve` 随机端口、stdout 三行协议（`OHLAO_PREVIEW_URL`/`OHLAO_SIDECAR_URL`/`OHLAO_SIDECAR_LOG`）、stdin EOF 自退、日志落现数据目录，见 `docs/sidecar-mode.md`。
- Rust 壳：ohlao-assistant PR #2（`feat/tauri-shell-20261228`，基于 main，`desktop-tauri/` 新增，不动现发布链）：主窗口/托盘/关窗到托盘/Ctrl+Alt+O/单实例/sidecar 守护（探活+崩溃重启上限 3 次+超限错误页）/退出先关 stdin 优雅退出、进程组与 Windows Job Object 兜底。identifier 定版 `com.ohlao.assistant`，**发布后不可改**。
- 并行分发：现 Go 壳单文件继续为默认分发；Rust 壳产物（Win NSIS/便携 zip、Linux deb/AppImage）作为并行包提供，数据目录与现壳一致，用户可互换启动不丢数据。合并顺序：tomodesk PR #1 → PR #2 → ohlao-assistant PR #1（发布链）与 PR #2（Rust 壳）互不阻塞，可任意序。
- 本机已验（Linux Xvfb+dbus）：真实 UI、托盘、热键注册、单实例唤起、关窗到托盘、kill 核心自动重启、关壳 stdin EOF 核心退出码 0 零残留、核心缺失错误页。未验：Win/Mac 真机 GUI（托盘点击/热键触发/Job Object 强杀回收/WebView2 渲染）、NSIS 安装卸载、AppImage 干净桌面启动——真机冒烟清单见 ohlao-assistant PR #2 说明。
- 阶段 2 已完成（2026-12-28，叠在 tomodesk PR #2 / ohlao-assistant PR #2 分支）：桌宠窗（4 个 Bind 改 Tauri command，前端零改动）、deeplink（scheme 由 edition 配置决定——开源 `tomodesk://`、ohlao edition `ohlao://`，核心不硬编码厂商 scheme；链接不带明文 Key，唤起预填+用户确认，Key 取保险库/手填）、自启动、系统通知、额度用量预警+通知中心（19 端聚合、unknown 诚实标注、阈值可配）、接入诊断修复向导（136 项诊断→备份→修复→复检、脱敏报告导出）。本机已验：Linux deeplink 唤起转发、明文 Key 链接拒绝、自启动 .desktop 生成/移除、桌宠透明窗+区域穿透、mock 网关预警全链路、坏配置诊断修复复检、前端逐页截图（桌面/窄屏/明暗）。未验：Win/Mac 真机 GUI 与通知 toast 视觉、NSIS 安装卸载、Mac Info.plist/LaunchAgent、真实网关余额字段。Mac 未签名预览包仍待出。
- 阶段 3：updater 决策（留核心 selfupdate 或迁官方 updater+签名密钥）、默认分发切 Tauri、Go 壳退役。
