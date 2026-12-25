param(
    [ValidateSet('windows', 'darwin', 'linux', 'all')]
    [string]$Target = 'all',
    [ValidateSet('oss', 'ohlao')]
    [string]$Edition = 'oss',
    [string]$Version = '',
    [switch]$ManifestsOnly,
    [switch]$SkipFrontend
)

$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent $here
$isOhlao = ($Edition -eq 'ohlao')
$gatewayName = if ($isOhlao) { "OHLAO " + [char]0x52A9 + [char]0x624B + ".exe" } else { 'TomoDesk.exe' }
$cliExeName = if ($isOhlao) { 'ohlao.exe' } else { 'tomo.exe' }
$macBinPrefix = if ($isOhlao) { 'ohlao-assistant-darwin-' } else { 'tomodesk-darwin-' }
$linuxBinPrefix = if ($isOhlao) { 'ohlao-linux-' } else { 'tomo-linux-' }
$goTagArgs = if ($isOhlao) { @('-tags', 'ohlao') } else { @() }
$distDir = Join-Path $here 'dist'
$payloadDir = Join-Path $here 'payload'
New-Item -ItemType Directory -Force -Path $distDir, $payloadDir | Out-Null

function Get-AppVersion([string]$ExplicitVersion) {
    if ($ExplicitVersion -and $ExplicitVersion.Trim().Length -gt 0) {
        return $ExplicitVersion.Trim().TrimStart('v')
    }
    if ($env:OHLAO_VERSION -and $env:OHLAO_VERSION.Trim().Length -gt 0) {
        return $env:OHLAO_VERSION.Trim().TrimStart('v')
    }
    $mainGo = Join-Path $here 'main.go'
    if (Test-Path -LiteralPath $mainGo) {
        $raw = [IO.File]::ReadAllText($mainGo, [Text.Encoding]::UTF8)
        $m = [regex]::Match($raw, '\bversion\s*=\s*"([^"]+)"')
        if ($m.Success) {
            return $m.Groups[1].Value.Trim().TrimStart('v')
        }
    }
    throw 'Unable to determine version from -Version, OHLAO_VERSION, or agapp/main.go'
}

function Compress-GzipFile([string]$SrcPath, [string]$DstPath) {
    $src = [IO.File]::ReadAllBytes($SrcPath)
    $dst = New-Object IO.MemoryStream
    $gzs = New-Object IO.Compression.GZipStream($dst, [IO.Compression.CompressionLevel]::Optimal, $true)
    $gzs.Write($src, 0, $src.Length)
    $gzs.Close()
    [IO.File]::WriteAllBytes($DstPath, $dst.ToArray())
}

function Find-SignTool {
    $cmd = Get-Command signtool.exe -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $kitsRoot = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin'
    if ($kitsRoot -and (Test-Path -LiteralPath $kitsRoot)) {
        $found = Get-ChildItem -LiteralPath $kitsRoot -Recurse -Filter 'signtool.exe' -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -match '\\x64\\signtool\.exe$' } |
            Sort-Object FullName -Descending |
            Select-Object -First 1
        if ($found) { return $found.FullName }
    }
    return $null
}

$script:winSignNoticePrinted = $false
function Invoke-OptionalWindowsSign([string]$FilePath) {
    $thumbprint = if ($env:SIGN_CERT_THUMBPRINT) { $env:SIGN_CERT_THUMBPRINT.Trim() } else { '' }
    $pfxPath = if ($env:SIGN_PFX_PATH) { $env:SIGN_PFX_PATH.Trim() } else { '' }
    $tsUrl = if ($env:SIGN_TIMESTAMP_URL -and $env:SIGN_TIMESTAMP_URL.Trim()) { $env:SIGN_TIMESTAMP_URL.Trim() } else { 'http://timestamp.digicert.com' }

    if (-not $thumbprint -and -not $pfxPath) {
        if (-not $script:winSignNoticePrinted) {
            Write-Host "[sign] Windows 代码签名未配置 (未设置 SIGN_CERT_THUMBPRINT / SIGN_PFX_PATH)，跳过签名。" -ForegroundColor DarkGray
            $script:winSignNoticePrinted = $true
        }
        return
    }

    $signTool = Find-SignTool
    if (-not $signTool) {
        Write-Warning "[sign] 已检测到 Windows 签名配置，但本机未找到 signtool.exe，跳过签名: $FilePath"
        return
    }

    $signArgs = @('sign', '/fd', 'SHA256', '/tr', $tsUrl, '/td', 'SHA256')
    if ($thumbprint) {
        if ($thumbprint -notmatch '^[0-9A-Fa-f]{40}$') {
            throw "[sign] SIGN_CERT_THUMBPRINT 格式非法（需为 40 位十六进制指纹）"
        }
        $signArgs += @('/sha1', $thumbprint)
    } else {
        if (-not (Test-Path -LiteralPath $pfxPath)) {
            throw "[sign] SIGN_PFX_PATH 文件不存在: $pfxPath"
        }
        $signArgs += @('/f', $pfxPath)
        if ($env:SIGN_PFX_PASSWORD) {
            $signArgs += @('/p', $env:SIGN_PFX_PASSWORD)
        }
    }
    $signArgs += @($FilePath)

    Write-Host ("[sign] 正在对 Windows 产物执行 Authenticode 签名: " + (Split-Path -Leaf $FilePath)) -ForegroundColor Cyan
    & $signTool @signArgs
    if ($LASTEXITCODE -ne 0) {
        throw "[sign] signtool.exe 签名失败: $FilePath"
    }
}

$script:macSignNoticePrinted = $false
function Invoke-OptionalMacSign([string]$FilePath) {
    $identity = if ($env:APPLE_SIGN_IDENTITY) { $env:APPLE_SIGN_IDENTITY.Trim() } else { '' }
    if (-not $identity) {
        if (-not $script:macSignNoticePrinted) {
            Write-Host "[sign] macOS 代码签名未配置 (未设置 APPLE_SIGN_IDENTITY)，跳过 codesign。" -ForegroundColor DarkGray
            $script:macSignNoticePrinted = $true
        }
        return
    }
    $codesign = Get-Command codesign -ErrorAction SilentlyContinue
    if (-not $codesign) {
        if (-not $script:macSignNoticePrinted) {
            Write-Host "[sign] 已配置 APPLE_SIGN_IDENTITY，但当前主机无 codesign 工具（交叉编译环境），跳过 macOS 签名。" -ForegroundColor Yellow
            $script:macSignNoticePrinted = $true
        }
        return
    }
    Write-Host ("[sign] 正在对 macOS 产物执行 Developer ID 签名: " + (Split-Path -Leaf $FilePath)) -ForegroundColor Cyan
    & $codesign.Source --force --options runtime --timestamp --sign $identity $FilePath
    if ($LASTEXITCODE -ne 0) {
        throw "[sign] codesign 签名失败: $FilePath"
    }
}

$resolvedVersion = Get-AppVersion $Version
$py = (Get-Command python -ErrorAction Stop).Source
$manifestUpdater = Join-Path $root 'packaging\update-manifests.py'

if ($ManifestsOnly) {
    if (-not (Test-Path -LiteralPath $manifestUpdater)) {
        throw "Manifest updater not found: $manifestUpdater"
    }
    $manifestArgs = @($manifestUpdater, '--version', $resolvedVersion, '--dist-dir', $distDir)
    if ($Target -ne 'all') { $manifestArgs += '--allow-partial' }
    & $py @manifestArgs
    if ($LASTEXITCODE -ne 0) { throw 'update-manifests.py failed' }
    return
}

Push-Location $here
try {
    # 0. 若存在 Vite/React 前端工程且未显式跳过，先编译前端产物到 agapp/ui/dist
    $frontendDir = Join-Path $root 'frontend'
    $frontendPkg = Join-Path $frontendDir 'package.json'
    if (-not $SkipFrontend -and (Test-Path -LiteralPath $frontendPkg)) {
        Push-Location $frontendDir
        try {
            $pnpmCmd = Get-Command pnpm -ErrorAction SilentlyContinue
            if ($pnpmCmd) {
                Write-Host '[frontend] Building React UI via pnpm build...' -ForegroundColor Cyan
                & $pnpmCmd.Source build
                if ($LASTEXITCODE -ne 0) { throw 'frontend pnpm build failed' }
            } else {
                $npmCmd = Get-Command npm -ErrorAction Stop
                Write-Host '[frontend] Building React UI via npm run build...' -ForegroundColor Cyan
                & $npmCmd.Source run build
                if ($LASTEXITCODE -ne 0) { throw 'frontend npm run build failed' }
            }
        } finally {
            Pop-Location
        }
    }

    $env:CGO_ENABLED = '0'
    $go = (Get-Command go -ErrorAction Stop).Source

    $buildWin = ($Target -eq 'windows' -or $Target -eq 'all')
    $buildMac = ($Target -eq 'darwin' -or $Target -eq 'all')
    $buildLinux = ($Target -eq 'linux' -or $Target -eq 'all')

    # 1. 编译对应平台的 language_server 垫片（可选签名后）gzip 写入 payload/
    $shimDir = Join-Path $root 'shim'
    $shimDist = Join-Path $shimDir 'dist'
    if ($isOhlao -and (Test-Path -LiteralPath $shimDir)) {
    New-Item -ItemType Directory -Force -Path $shimDist | Out-Null
    Push-Location $shimDir
    try {
        if ($buildWin) {
            $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
            $winShimPath = Join-Path $shimDist 'language_server.exe'
            & $go build -trimpath -ldflags '-s -w -H=windowsgui' -o $winShimPath .
            if ($LASTEXITCODE -ne 0) { throw 'windows shim build failed' }
            Invoke-OptionalWindowsSign $winShimPath
            Compress-GzipFile $winShimPath (Join-Path $payloadDir 'language_server.exe.gz')
        }
        if ($buildMac) {
            foreach ($arch in @('arm64', 'amd64')) {
                $env:GOOS = 'darwin'; $env:GOARCH = $arch
                $bin = Join-Path $shimDist ("language_server_darwin_$arch")
                & $go build -trimpath -ldflags '-s -w' -o $bin .
                if ($LASTEXITCODE -ne 0) { throw "darwin/$arch shim build failed" }
                Invoke-OptionalMacSign $bin
                Compress-GzipFile $bin (Join-Path $payloadDir ("language_server_darwin_$arch.gz"))
            }
        }
    } finally { Pop-Location }
    }

    # 2. Windows 图标资源
    if ($buildWin) {
        $windres = $null
        $cmdWindres = Get-Command windres -ErrorAction SilentlyContinue
        if ($cmdWindres) {
            $windres = $cmdWindres.Source
        } elseif (Test-Path 'G:\DevTools\mingw64\bin\windres.exe') {
            $windres = 'G:\DevTools\mingw64\bin\windres.exe'
        }
        if ($windres -and (Test-Path 'app.rc') -and (Test-Path 'app.ico')) {
            & $windres -i app.rc -O coff -o rsrc_windows_amd64.syso
            if ($LASTEXITCODE -ne 0) { throw 'windres resource compile failed' }
        }
    }

    # 3. 编译 OHLAO 助手（Windows + macOS arm64/amd64 + Linux amd64/arm64 CLI）并执行可选代码签名
    if ($buildWin) {
        $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
        $outPath = Join-Path $distDir $gatewayName
        & $go build @goTagArgs -trimpath -ldflags '-s -w -H=windowsgui' -o $outPath .
        if ($LASTEXITCODE -ne 0) { throw 'windows build failed' }
        Invoke-OptionalWindowsSign $outPath
        "built: $outPath (" + [math]::Round((Get-Item -LiteralPath $outPath).Length/1MB, 1) + " MB)"

        $cliOutPath = Join-Path $distDir $cliExeName
        & $go build @goTagArgs -trimpath -ldflags '-s -w' -o $cliOutPath .
        if ($LASTEXITCODE -ne 0) { throw 'windows cli build failed' }
        Invoke-OptionalWindowsSign $cliOutPath
        "built: $cliOutPath (" + [math]::Round((Get-Item -LiteralPath $cliOutPath).Length/1MB, 1) + " MB)"
    }
    if ($buildMac) {
        foreach ($arch in @('arm64', 'amd64')) {
            $env:GOOS = 'darwin'; $env:GOARCH = $arch
            $outPath = Join-Path $distDir ($macBinPrefix + $arch)
            & $go build @goTagArgs -trimpath -ldflags '-s -w' -o $outPath .
            if ($LASTEXITCODE -ne 0) { throw "darwin/$arch build failed" }
            Invoke-OptionalMacSign $outPath
            "built: $outPath (" + [math]::Round((Get-Item -LiteralPath $outPath).Length/1MB, 1) + " MB)"
        }
    }
    if ($buildLinux) {
        foreach ($arch in @('amd64', 'arm64')) {
            $env:GOOS = 'linux'; $env:GOARCH = $arch
            $outPath = Join-Path $distDir ($linuxBinPrefix + $arch)
            & $go build @goTagArgs -trimpath -ldflags '-s -w' -o $outPath .
            if ($LASTEXITCODE -ne 0) { throw "linux/$arch build failed" }
            "built: $outPath (" + [math]::Round((Get-Item -LiteralPath $outPath).Length/1MB, 1) + " MB)"
        }
    }

    # 4. 打包 ZIP 与 SHA256SUMS.txt
    if ($isOhlao -and ($buildWin -or $buildMac)) {
        & $py (Join-Path $here 'package-zips.py') '--version' $resolvedVersion
        if ($LASTEXITCODE -ne 0) { throw 'package-zips.py failed' }
    }

    # 5. 自动回填 packaging/ 下 WinGet / Scoop / Homebrew 分发清单版本号与全平台 SHA-256
    if ($isOhlao -and (Test-Path -LiteralPath $manifestUpdater)) {
        $manifestArgs = @($manifestUpdater, '--version', $resolvedVersion, '--dist-dir', $distDir)
        if ($Target -ne 'all') { $manifestArgs += '--allow-partial' }
        & $py @manifestArgs
        if ($LASTEXITCODE -ne 0) { throw 'update-manifests.py failed' }
    }
} finally { Pop-Location }
