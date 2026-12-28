#!/usr/bin/env bash
set -euo pipefail

# MuserQuest installer for macOS and Linux. Windows users: run install.ps1 in PowerShell.
# Single static binary: no Python or other runtime required.
# Usage:
#   ./install.sh                 # interactive setup, no daemon
#   ./install.sh --agent codex   # choose Codex CLI
#   ./install.sh --agent codex --daemon  # codex/claude/gemini/opencode
#   ./install.sh --yes           # non-interactive defaults

AGENT=""
ENABLE_DAEMON=0
YES=0
while [ $# -gt 0 ]; do
  case "$1" in
    --agent) AGENT="${2:-}"; shift 2 ;;
    --daemon) ENABLE_DAEMON=1; shift ;;
    --yes) YES=1; shift ;;
    -h|--help) grep '^#' "$0" | head -20; exit 0 ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
done

SRC_DIR="$(cd "$(dirname "$0")" && pwd)"
MUSERQUEST_HOME="${MUSERQUEST_HOME:-$HOME/.muserquest}"
APP_DIR="$MUSERQUEST_HOME/app"
BIN_DIR="$HOME/.local/bin"

if [ ! -x "$SRC_DIR/muserquest" ]; then
  echo "未找到 muserquest 二进制。请下载与你的平台匹配的安装包（macOS 选 darwin，Linux 选 linux）。" >&2
  exit 1
fi
if ! command -v git >/dev/null 2>&1; then
  echo "提示：未检测到 Git。Git 是必需依赖（worktree 隔离靠它），请按官方渠道安装：https://git-scm.com/downloads"
  case "$(uname -s)" in
    Darwin) echo "  macOS 也可运行：xcode-select --install" ;;
    Linux) echo "  Linux 可用系统包管理器安装 git 包。" ;;
  esac
  echo "  装好后重新运行本安装脚本，或直接运行 muserquest doctor 确认。"
fi

# Migrate pre-rename configuration without deleting the old directory.
if [ -d "$HOME/.musecode" ] && [ ! -e "$MUSERQUEST_HOME/config.json" ]; then
  mkdir -p "$MUSERQUEST_HOME"
  [ -f "$HOME/.musecode/config.json" ] && cp "$HOME/.musecode/config.json" "$MUSERQUEST_HOME/config.json"
  [ -f "$HOME/.musecode/projects.json" ] && cp "$HOME/.musecode/projects.json" "$MUSERQUEST_HOME/projects.json"
  echo "已迁移旧版配置到 ${MUSERQUEST_HOME}（旧目录保留未删）。"
fi
mkdir -p "$APP_DIR" "$BIN_DIR"
# Remove legacy Python-era files when upgrading from <=0.2.2.
rm -rf "$APP_DIR/bin" "$APP_DIR/tests"
for item in templates docs examples bridge README.md README.en.md VERSION LICENSE CHANGELOG.md CONTRIBUTING.md SECURITY.md install.sh install.ps1 uninstall.sh uninstall.ps1; do
  if [ -e "$SRC_DIR/$item" ]; then
    rm -rf "$APP_DIR/$item"
    cp -R "$SRC_DIR/$item" "$APP_DIR/$item"
  fi
done
cp "$SRC_DIR/muserquest" "$APP_DIR/muserquest"
chmod +x "$APP_DIR/muserquest" "$APP_DIR/install.sh" "$APP_DIR/uninstall.sh" || true
ln -sf "$APP_DIR/muserquest" "$BIN_DIR/muserquest"

echo "MuserQuest 已安装到：$APP_DIR"
echo "命令入口：$BIN_DIR/muserquest"
case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *)
    echo "提示：$BIN_DIR 还不在 PATH 里，终端里直接敲 muserquest 会找不到命令。"
    echo "复制下面两行到终端运行一次即可修复（之后新开终端自动生效）："
    case "${SHELL:-}" in
      *zsh) RC="$HOME/.zshrc" ;;
      *bash) RC="$HOME/.bashrc" ;;
      *) if [ "$(uname -s)" = "Darwin" ]; then RC="$HOME/.zshrc"; else RC="$HOME/.bashrc"; fi ;;
    esac
    echo "  echo 'export PATH=\"\$HOME/.local/bin:\$PATH\"' >> $RC"
    echo "  source $RC"
    ;;
esac

if [ -n "$AGENT" ]; then
  "$BIN_DIR/muserquest" setup --agent "$AGENT" || true
elif [ "$YES" -eq 1 ]; then
  if [ -f "$MUSERQUEST_HOME/config.json" ]; then
    "$BIN_DIR/muserquest" doctor || true
  else
    "$BIN_DIR/muserquest" setup --agent codex || true
  fi
else
  "$BIN_DIR/muserquest" setup || true
fi

if [ "$ENABLE_DAEMON" -eq 1 ]; then
  "$BIN_DIR/muserquest" service install || echo "后台服务安装未完成，可手动运行：muserquest bridge daemon"
fi

echo
echo "下一步："
echo "1) muserquest doctor"
echo "2) muserquest init ~/Projects/MyApp --agent ${AGENT:-codex}"
echo "3) 对 MuserQuest 说：/muserquest + 你的需求"
