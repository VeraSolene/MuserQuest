# MuserQuest one-line installer for Windows (PowerShell).
#
#   irm https://muser.quest/install.ps1 | iex
#
# `irm | iex` cannot take parameters, so options come from environment
# variables; set them before running the one-liner if needed:
#   $env:MUSERQUEST_AGENT = "codex"        # codex/claude/gemini/opencode
#   $env:MUSERQUEST_DAEMON = "1"           # install the Bridge service
#   $env:MUSERQUEST_WORKSPACE = "C:\Users\you\muserquest"
#   $env:MUSERQUEST_SKIP_MUSE_AUTH = "1"   # skip guided Muse folder step
#   $env:MUSERQUEST_VERSION = "0.8.0"      # default: pinned below
#   $env:MUSERQUEST_DOWNLOAD_BASE = "https://muser.quest/releases"
#   $env:MUSERQUEST_ALLOW_HTTP = "1"       # allow http://127.0.0.1 / localhost
#                                          # download base (local testing only)
#
# Downloads the prebuilt binary, verifies its SHA256 against the published
# checksum file, and installs it to %USERPROFILE%\.local\bin.
# No Go, Python, or other runtime is required.
#
# Asset layout: $BASE/v<version>/muserquest-<version>-windows-amd64.exe
#               $BASE/v<version>/SHA256SUMS-binaries-<version>.txt
$ErrorActionPreference = "Stop"
try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 } catch {}

$Version = if ($env:MUSERQUEST_VERSION) { $env:MUSERQUEST_VERSION } else { "0.8.0" }
$Base = if ($env:MUSERQUEST_DOWNLOAD_BASE) { $env:MUSERQUEST_DOWNLOAD_BASE } else { "https://muser.quest/releases" }
$Agent = if ($env:MUSERQUEST_AGENT) { $env:MUSERQUEST_AGENT } else { "" }
$Daemon = if ($env:MUSERQUEST_DAEMON) { $env:MUSERQUEST_DAEMON } else { "0" }
$WorkspaceDir = if ($env:MUSERQUEST_WORKSPACE) { $env:MUSERQUEST_WORKSPACE } else { Join-Path $HOME "muserquest" }

function Show-MuseAuthorization {
  param([string]$Path)
  Write-Host "Muse 授权目录（让项目侧聊读取本地审查材料）："
  Write-Host "  目录：$Path"
  Write-Host "  1. 打开 Muse → Settings → File system access → Allowed folders"
  Write-Host "  2. 点击 Add folder，选择上面的目录"
  Write-Host "  3. 确认列表中出现该目录；只授权这个 MuserQuest 目录，不要授权整个主目录"
}

if ($Agent -and $Agent -notin @("codex", "claude", "gemini", "opencode")) {
  throw "Worker 只能是 codex/claude/gemini/opencode，收到：$Agent。请设置 `$env:MUSERQUEST_AGENT 后重试。"
}
if ($Daemon -notin @("0", "1", "true", "false")) {
  throw "MUSERQUEST_DAEMON 只能是 0 或 1，收到：$Daemon。"
}
$InstallDaemon = $Daemon -in @("1", "true")

# Version is pinned by default; never silently install an unpinned "latest".
if ($Version -notmatch '^[0-9][0-9A-Za-z.-]*$' -or $Version.Contains("..")) {
  throw "版本号不合法：$Version"
}

$Base = $Base.TrimEnd("/")
if ($Base -like "https://*") {
  # ok
} elseif (($Base -like "http://127.0.0.1*") -or ($Base -like "http://localhost*")) {
  if ($env:MUSERQUEST_ALLOW_HTTP -ne "1") {
    throw "下载基址使用 http 需要显式设置 `$env:MUSERQUEST_ALLOW_HTTP = `"1`"（仅限本机测试）：$Base"
  }
} else {
  throw "下载基址必须使用 https：$Base"
}

# --- Detect architecture ---------------------------------------------------
$ArchRaw = $env:PROCESSOR_ARCHITECTURE
if ($ArchRaw -eq "ARM64") {
  throw "暂不支持 Windows ARM64。MuserQuest 目前提供 Windows x64（AMD64）版本；如需 ARM64 支持，请到 https://muser.quest 反馈。"
}
if ($ArchRaw -ne "AMD64") {
  throw "不支持的 CPU 架构：$ArchRaw（目前支持 Windows x64 / AMD64）。"
}

$Asset = "muserquest-$Version-windows-amd64.exe"
$Sums = "SHA256SUMS-binaries-$Version.txt"
$AssetUrl = "$Base/v$Version/$Asset"
$SumsUrl = "$Base/v$Version/$Sums"

$TmpDir = Join-Path ([IO.Path]::GetTempPath()) ("muserquest-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null
try {
  Write-Host "正在下载 MuserQuest $Version（windows/amd64）…"
  $SumsPath = Join-Path $TmpDir $Sums
  $AssetPath = Join-Path $TmpDir $Asset
  try {
    Invoke-WebRequest -UseBasicParsing -Uri $SumsUrl -OutFile $SumsPath
  } catch {
    throw "下载校验和文件失败：$SumsUrl`n请检查网络连接后重试；若持续失败，请到 https://muser.quest 查看最新安装方式。原始错误：$($_.Exception.Message)"
  }
  try {
    Invoke-WebRequest -UseBasicParsing -Uri $AssetUrl -OutFile $AssetPath
  } catch {
    throw "下载 MuserQuest 二进制失败：$AssetUrl`n请检查网络连接后重试；若持续失败，请到 https://muser.quest 查看最新安装方式。原始错误：$($_.Exception.Message)"
  }

  # --- Verify SHA256 (fail closed: nothing is installed on mismatch) -------
  $Expected = $null
  foreach ($line in Get-Content -LiteralPath $SumsPath) {
    $parts = $line -split '\s+', 2
    if ($parts.Count -eq 2 -and ($parts[1].Trim() -eq $Asset -or $parts[1].Trim() -eq "*$Asset")) {
      $Expected = $parts[0].Trim()
      break
    }
  }
  if (-not $Expected) {
    throw "校验和文件中没有 $Asset 的记录，已中止安装（未安装任何文件）。"
  }
  $Actual = (Get-FileHash -LiteralPath $AssetPath -Algorithm SHA256).Hash
  if ($Actual.ToLowerInvariant() -ne $Expected.ToLowerInvariant()) {
    throw "SHA256 校验失败，已中止安装（未安装任何文件）。`n  期望：$($Expected.ToLowerInvariant())`n  实际：$($Actual.ToLowerInvariant())`n这可能意味着下载损坏或文件被篡改。请重新运行安装命令；若持续失败，请勿继续，并到 https://muser.quest 核对校验和。"
  }
  Write-Host "SHA256 校验通过。"

  # --- Install -------------------------------------------------------------
  $BinDir = Join-Path $HOME ".local\bin"
  $Exe = Join-Path $BinDir "muserquest.exe"
  $MuserQuestHome = if ($env:MUSERQUEST_HOME) { $env:MUSERQUEST_HOME } else { Join-Path $HOME ".muserquest" }
  $AppDir = Join-Path $MuserQuestHome "app"
  New-Item -ItemType Directory -Force -Path $BinDir, $MuserQuestHome | Out-Null

  # Migrate pre-rename configuration without deleting the old directory.
  $LegacyHome = Join-Path $HOME ".musecode"
  if ((Test-Path $LegacyHome) -and -not (Test-Path (Join-Path $MuserQuestHome "config.json"))) {
    foreach ($name in @("config.json", "projects.json")) {
      $legacyFile = Join-Path $LegacyHome $name
      if (Test-Path $legacyFile) { Copy-Item -Force $legacyFile (Join-Path $MuserQuestHome $name) }
    }
    Write-Host "已迁移旧版配置到 $MuserQuestHome（旧目录保留未删）。"
  }

  # Top-level workspace for projects and Muse-readable review materials.
  # Never overwrite an existing directory's contents.
  $WorkspaceExisted = Test-Path -LiteralPath $WorkspaceDir
  if ($WorkspaceExisted -and -not (Test-Path -LiteralPath $WorkspaceDir -PathType Container)) {
    throw "MuserQuest 工作目录不是目录：$WorkspaceDir"
  }
  if (-not $WorkspaceExisted) {
    New-Item -ItemType Directory -Force -Path $WorkspaceDir, (Join-Path $WorkspaceDir "projects") | Out-Null
    Write-Host "已创建 MuserQuest 顶层工作目录：$WorkspaceDir"
    Write-Host "项目目录：$(Join-Path $WorkspaceDir 'projects')（每个开发项目使用独立子目录）"
  } else {
    $WorkspaceHasContent = [bool](Get-ChildItem -LiteralPath $WorkspaceDir -Force | Select-Object -First 1)
    if (-not $WorkspaceHasContent) {
      New-Item -ItemType Directory -Force -Path (Join-Path $WorkspaceDir "projects") | Out-Null
    }
    Write-Host "使用已有 MuserQuest 顶层工作目录：${WorkspaceDir}（保留现有内容）"
  }
  # Remove legacy Python-era files when upgrading from <=0.2.2.
  # User configuration and projects are never touched.
  foreach ($legacy in @("bin", "tests")) {
    $legacyPath = Join-Path $AppDir $legacy
    if (Test-Path $legacyPath) { Remove-Item -Recurse -Force $legacyPath }
  }
  $LegacyWrapper = Join-Path $BinDir "muserquest.cmd"
  if (Test-Path $LegacyWrapper) { Remove-Item -Force $LegacyWrapper }

  # Atomic replace: stage inside the target directory, then move over.
  $Staged = Join-Path $BinDir (".muserquest.tmp." + [Guid]::NewGuid().ToString("N") + ".exe")
  Copy-Item -Force $AssetPath $Staged
  try {
    Move-Item -Force $Staged $Exe
  } catch {
    Remove-Item -Force $Staged -ErrorAction SilentlyContinue
    throw "安装失败：无法写入 $Exe。若 MuserQuest 正在运行，请先关闭它再重试。原始错误：$($_.Exception.Message)"
  }

  Write-Host "MuserQuest $Version 已安装到：$Exe"

  if (($env:Path -split ";") -notcontains $BinDir) {
    Write-Host "提示：$BinDir 还不在 PATH 里，终端里直接敲 muserquest 会找不到命令。"
    Write-Host "复制下面一行到 PowerShell 运行一次即可修复，然后关掉 PowerShell 重新打开："
    Write-Host '  [Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path","User") + ";$HOME\.local\bin", "User")'
  }

  if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
    Write-Host "提示：未检测到 Git。Git 是必需依赖（worktree 隔离靠它），请按官方渠道安装：https://git-scm.com/download/win"
    Write-Host "  也可在 PowerShell 运行：winget install --id Git.Git -e"
    Write-Host "  装好后运行 muserquest doctor 确认。"
  }

  # --- Agent setup ---------------------------------------------------------
  if ($Agent) {
    & $Exe setup --agent $Agent
    if ($LASTEXITCODE -ne 0) { Write-Host "提示：Agent 设置未完成，可稍后运行：muserquest setup --agent $Agent" }
  } elseif (-not [Console]::IsInputRedirected) {
    & $Exe setup
    if ($LASTEXITCODE -ne 0) { Write-Host "提示：Agent 设置未完成，可稍后运行：muserquest setup" }
  } else {
    Write-Host "下一步：运行 muserquest setup 选择执行 Agent（Codex 或 Claude）。"
  }

  if ($InstallDaemon) {
    & $Exe service install
    if ($LASTEXITCODE -ne 0) { Write-Host "提示：后台服务安装未完成，可手动运行：muserquest bridge daemon" }
  }

  if ($env:MUSERQUEST_SKIP_MUSE_AUTH -eq "1") {
    Write-Host "已跳过 Muse 授权目录步骤（MUSERQUEST_SKIP_MUSE_AUTH=1）；稍后可手动授权：$WorkspaceDir"
  } else {
    Show-MuseAuthorization $WorkspaceDir
    Write-Host "  授权完成后，项目侧聊即可读取本地审查材料。"
  }

  Write-Host ""
  Write-Host "下一步："
  Write-Host "1) muserquest doctor"
  $AgentForInit = if ($Agent) { $Agent } else { "codex" }
  $InitExample = Join-Path $WorkspaceDir "projects\MyApp"
  Write-Host "2) muserquest init `"$InitExample`" --agent $AgentForInit"
  Write-Host "3) 对 MuserQuest 说：/muserquest + 你的需求"
} finally {
  Remove-Item -Recurse -Force $TmpDir -ErrorAction SilentlyContinue
}
