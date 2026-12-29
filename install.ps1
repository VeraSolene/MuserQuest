param(
  [ValidateSet("codex", "claude", "gemini", "opencode")]
  [string]$Agent = "",
  [switch]$Daemon,
  [switch]$Yes
)
$ErrorActionPreference = "Stop"
# Environment overrides:
#   MUSERQUEST_HOME       config/app dir (default: ~/.muserquest)
#   MUSERQUEST_WORKSPACE  top-level workspace dir (default: ~/muserquest)
#   MUSERQUEST_SKIP_MUSE_AUTH=1  skip the guided Muse allowed-folder step
# Single static binary: no Python or other runtime required.
$SrcDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$MuserQuestHome = if ($env:MUSERQUEST_HOME) { $env:MUSERQUEST_HOME } else { Join-Path $HOME ".muserquest" }
$AppDir = Join-Path $MuserQuestHome "app"
$BinDir = Join-Path $HOME ".local\bin"
$Exe = Join-Path $BinDir "muserquest.exe"
$WorkspaceDir = if ($env:MUSERQUEST_WORKSPACE) { $env:MUSERQUEST_WORKSPACE } else { Join-Path $HOME "muserquest" }

function Show-MuseAuthorization {
  param([string]$Path)
  Write-Host "Muse 授权目录（让项目侧聊读取本地审查材料）："
  Write-Host "  目录：$Path"
  Write-Host "  1. 打开 Muse → Settings → File system access → Allowed folders"
  Write-Host "  2. 点击 Add folder，选择上面的目录"
  Write-Host "  3. 确认列表中出现该目录；只授权这个 MuserQuest 目录，不要授权整个主目录"
}

if (-not (Test-Path (Join-Path $SrcDir "muserquest.exe"))) {
  throw "未找到 muserquest.exe。请下载 Windows 安装包（MuserQuest-0.10.2-windows-amd64.zip）。"
}
if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
  Write-Host "提示：未检测到 Git。Git 是必需依赖（worktree 隔离靠它），请按官方渠道安装：https://git-scm.com/download/win"
  Write-Host "  也可在 PowerShell 运行：winget install --id Git.Git -e"
  Write-Host "  装好后重新运行本安装脚本，或直接运行 muserquest doctor 确认。"
}

# Migrate pre-rename configuration without deleting the old directory.
$LegacyHome = Join-Path $HOME ".musecode"
if ((Test-Path $LegacyHome) -and -not (Test-Path (Join-Path $MuserQuestHome "config.json"))) {
  New-Item -ItemType Directory -Force -Path $MuserQuestHome | Out-Null
  foreach ($name in @("config.json", "projects.json")) {
    $legacyFile = Join-Path $LegacyHome $name
    if (Test-Path $legacyFile) { Copy-Item -Force $legacyFile (Join-Path $MuserQuestHome $name) }
  }
  Write-Host "已迁移旧版配置到 $MuserQuestHome（旧目录保留未删）。"
}

# Top-level workspace for user projects and Muse-readable review materials.
# Fails on a file, never overwrites existing content.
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
New-Item -ItemType Directory -Force -Path $AppDir, $BinDir | Out-Null
# Remove legacy Python-era files when upgrading from <=0.2.2.
foreach ($legacy in @("bin", "tests")) {
  $legacyPath = Join-Path $AppDir $legacy
  if (Test-Path $legacyPath) { Remove-Item -Recurse -Force $legacyPath }
}
foreach ($item in @("templates", "docs", "examples", "bridge", "skills", "README.md", "README.en.md", "VERSION", "LICENSE", "CHANGELOG.md", "CONTRIBUTING.md", "SECURITY.md", "install.sh", "install.ps1", "uninstall.sh", "uninstall.ps1")) {
  $src = Join-Path $SrcDir $item
  if (Test-Path $src) {
    $dest = Join-Path $AppDir $item
    if (Test-Path $dest) { Remove-Item -Recurse -Force $dest }
    Copy-Item -Recurse -Force $src $dest
  }
}
Copy-Item -Force (Join-Path $SrcDir "muserquest.exe") (Join-Path $AppDir "muserquest.exe")
Copy-Item -Force (Join-Path $SrcDir "muserquest.exe") $Exe
# Remove the pre-0.3.0 Python wrapper if present.
$LegacyWrapper = Join-Path $BinDir "muserquest.cmd"
if (Test-Path $LegacyWrapper) { Remove-Item -Force $LegacyWrapper }

Write-Host "MuserQuest 已安装到：$AppDir"
Write-Host "命令入口：$Exe"
if (($env:Path -split ";") -notcontains $BinDir) {
  Write-Host "提示：$BinDir 还不在 PATH 里，终端里直接敲 muserquest 会找不到命令。"
  Write-Host "复制下面一行到 PowerShell 运行一次即可修复，然后关掉 PowerShell 重新打开："
  Write-Host '  [Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path","User") + ";$HOME\.local\bin", "User")'
}

if ($Agent) {
  & $Exe setup --agent $Agent
} elseif ($Yes) {
  if (Test-Path (Join-Path $MuserQuestHome "config.json")) { & $Exe doctor } else { & $Exe setup --agent codex }
} else {
  & $Exe setup
}

if ($Daemon) {
  & $Exe service install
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
$InitExample = Join-Path $WorkspaceDir "projects\MyApp"
Write-Host "2) muserquest init `"$InitExample`""
Write-Host "   创建项目时会列出 Worker 和模型供选择；未安装的内置 CLI 会自动安装。"
Write-Host "3) 对 MuserQuest 说：/muserquest + 你的需求"
