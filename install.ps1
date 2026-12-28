param(
  [ValidateSet("codex", "claude", "gemini", "opencode")]
  [string]$Agent = "",
  [switch]$Daemon,
  [switch]$Yes
)
$ErrorActionPreference = "Stop"
# Single static binary: no Python or other runtime required.
$SrcDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$MuserQuestHome = if ($env:MUSERQUEST_HOME) { $env:MUSERQUEST_HOME } else { Join-Path $HOME ".muserquest" }
$AppDir = Join-Path $MuserQuestHome "app"
$BinDir = Join-Path $HOME ".local\bin"
$Exe = Join-Path $BinDir "muserquest.exe"

if (-not (Test-Path (Join-Path $SrcDir "muserquest.exe"))) {
  throw "未找到 muserquest.exe。请下载 Windows 安装包（MuserQuest-0.7.0-windows-amd64.zip）。"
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
New-Item -ItemType Directory -Force -Path $AppDir, $BinDir | Out-Null
# Remove legacy Python-era files when upgrading from <=0.2.2.
foreach ($legacy in @("bin", "tests")) {
  $legacyPath = Join-Path $AppDir $legacy
  if (Test-Path $legacyPath) { Remove-Item -Recurse -Force $legacyPath }
}
foreach ($item in @("templates", "docs", "examples", "bridge", "README.md", "README.en.md", "VERSION", "LICENSE", "CHANGELOG.md", "CONTRIBUTING.md", "SECURITY.md", "install.sh", "install.ps1", "uninstall.sh", "uninstall.ps1")) {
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

Write-Host ""
Write-Host "下一步："
Write-Host "1) muserquest doctor"
Write-Host "2) muserquest init $HOME\Projects\MyApp --agent codex"
Write-Host "3) 对 MuserQuest 说：/muserquest + 你的需求"
