param([switch]$Purge)
$ErrorActionPreference = "SilentlyContinue"
$MuserQuestHome = if ($env:MUSERQUEST_HOME) { $env:MUSERQUEST_HOME } else { Join-Path $HOME ".muserquest" }
$Exe = Join-Path $HOME ".local\bin\muserquest.exe"
$LegacyWrapper = Join-Path $HOME ".local\bin\muserquest.cmd"
if (Test-Path $Exe) { & $Exe service uninstall }
Remove-Item -Force $Exe
Remove-Item -Force $LegacyWrapper
# Only the program directory is removed; user projects are never touched.
Remove-Item -Recurse -Force (Join-Path $MuserQuestHome "app")
if ($Purge) {
  Remove-Item -Recurse -Force $MuserQuestHome
  Write-Host "MuserQuest 已完全卸载（包括配置）。你的项目目录不受影响。"
} else {
  Write-Host "MuserQuest 程序已卸载；配置保留在 $MuserQuestHome。完全删除请运行 uninstall.ps1 -Purge。你的项目目录不受影响。"
}
