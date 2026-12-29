#!/usr/bin/env bash
set -euo pipefail

# MuserQuest installer for macOS and Linux. Windows users: run install.ps1 in PowerShell.
# Single static binary: no Python or other runtime required.
# Usage:
#   ./install.sh                 # interactive setup, no daemon
#   ./install.sh --agent codex   # choose Codex CLI
#   ./install.sh --agent codex --daemon  # codex/claude/gemini/opencode
#   ./install.sh --yes           # non-interactive defaults
#
# Environment overrides:
#   MUSERQUEST_HOME       config/app dir (default: ~/.muserquest)
#   MUSERQUEST_WORKSPACE  top-level workspace dir (default: ~/muserquest)
#   MUSERQUEST_SKIP_MUSE_AUTH=1  skip the guided Muse allowed-folder step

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
WORKSPACE_DIR="${MUSERQUEST_WORKSPACE:-$HOME/muserquest}"

create_workspace() {
  if [ -e "$WORKSPACE_DIR" ] && [ ! -d "$WORKSPACE_DIR" ]; then
    echo "错误：MuserQuest 工作目录不是目录：$WORKSPACE_DIR" >&2
    exit 1
  fi
  if [ ! -d "$WORKSPACE_DIR" ]; then
    mkdir -p "$WORKSPACE_DIR/projects"
    echo "已创建 MuserQuest 顶层工作目录：$WORKSPACE_DIR"
    echo "项目目录：$WORKSPACE_DIR/projects（每个开发项目使用独立子目录）"
  else
    # Never replace an existing workspace. Only add projects/ when the
    # directory is still empty, so a source checkout at this path stays
    # untouched.
    if [ -z "$(ls -A "$WORKSPACE_DIR" 2>/dev/null || true)" ]; then
      mkdir -p "$WORKSPACE_DIR/projects"
    fi
    echo "使用已有 MuserQuest 顶层工作目录：${WORKSPACE_DIR}（保留现有内容）"
  fi
}

show_muse_authorization() {
  echo "Muse 授权目录（让项目侧聊读取本地审查材料）："
  echo "  目录：$WORKSPACE_DIR"
  echo "  1. 打开 Muse → Settings → File system access → Allowed folders"
  echo "  2. 点击 Add folder，选择上面的目录"
  echo "  3. 确认列表中出现该目录；只授权这个 MuserQuest 目录，不要授权整个主目录"
}

muse_authorization_step() {
  if [ "${MUSERQUEST_SKIP_MUSE_AUTH:-0}" = "1" ]; then
    echo "已跳过 Muse 授权目录步骤（MUSERQUEST_SKIP_MUSE_AUTH=1）；稍后可手动授权：$WORKSPACE_DIR"
    return 0
  fi
  show_muse_authorization
  if [ "$(uname -s)" = "Darwin" ] && [ -d "/Applications/Muse.app" ] && [ "$YES" -eq 0 ]; then
    if [ -r /dev/tty ]; then
      printf "是否现在打开 Muse 完成目录授权？[Y/n] " >/dev/tty
      IFS= read -r auth_answer < /dev/tty || auth_answer=""
      case "$auth_answer" in
        ""|y|Y|yes|YES)
          open -a Muse >/dev/null 2>&1 || true
          echo "已打开 Muse。请按上面的步骤添加目录：$WORKSPACE_DIR"
          printf "完成授权后按回车继续安装…" >/dev/tty
          IFS= read -r _ < /dev/tty || true
          ;;
        *)
          echo "已跳过自动打开 Muse；请稍后按上面的步骤手动授权。"
          ;;
      esac
    else
      echo "（当前无交互终端，未自动打开 Muse；请稍后手动完成上面的授权步骤。）"
    fi
  elif [ "$YES" -eq 1 ]; then
    echo "（--yes 模式不打开 Muse；请稍后手动完成上面的授权步骤。）"
  fi
}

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
create_workspace
mkdir -p "$APP_DIR" "$BIN_DIR"
# Remove legacy Python-era files when upgrading from <=0.2.2.
rm -rf "$APP_DIR/bin" "$APP_DIR/tests"
for item in templates docs examples bridge skills README.md README.en.md VERSION LICENSE CHANGELOG.md CONTRIBUTING.md SECURITY.md install.sh install.ps1 uninstall.sh uninstall.ps1; do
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

muse_authorization_step

echo
echo "下一步："
echo "1) muserquest doctor"
echo "2) muserquest init \"$WORKSPACE_DIR/projects/MyApp\""
echo "   创建项目时会列出 Worker 和模型供选择；未安装的内置 CLI 会自动安装。"
echo "3) 对 MuserQuest 说：/muserquest + 你的需求"
