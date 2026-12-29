#!/bin/sh
# MuserQuest one-line installer for macOS and Linux.
#
#   curl -fsSL https://muser.quest/install.sh | sh
#   curl -fsSL https://muser.quest/install.sh | sh -s -- --agent codex --daemon
#
# Downloads the prebuilt binary for this platform, verifies its SHA256
# against the published checksum file, and installs it to ~/.local/bin.
# No Go, Python, or other runtime is required.
#
# Environment overrides:
#   MUSERQUEST_VERSION        version to install (default: pinned below)
#   MUSERQUEST_DOWNLOAD_BASE  download base URL (default: https://muser.quest/releases)
#   MUSERQUEST_AGENT          codex|claude|gemini|opencode
#   MUSERQUEST_DAEMON         1 to install the Bridge background service
#   MUSERQUEST_WORKSPACE      top-level workspace dir (default: ~/muserquest)
#   MUSERQUEST_SKIP_MUSE_AUTH 1 to skip the guided Muse allowed-folder step
#   MUSERQUEST_ALLOW_HTTP     1 to allow an http://127.0.0.1 or http://localhost
#                             download base (local testing only)
#
# Asset layout: $BASE/v<version>/muserquest-<version>-<os>-<arch>
#               $BASE/v<version>/SHA256SUMS-binaries-<version>.txt
set -eu

VERSION="${MUSERQUEST_VERSION:-0.10.2}"
BASE="${MUSERQUEST_DOWNLOAD_BASE:-https://muser.quest/releases}"
AGENT="${MUSERQUEST_AGENT:-}"
DAEMON="${MUSERQUEST_DAEMON:-0}"
YES=0

err() { echo "错误：$1" >&2; }
die() { err "$1"; exit 1; }

WORKSPACE_DIR="${MUSERQUEST_WORKSPACE:-$HOME/muserquest}"

create_workspace() {
  if [ -e "$WORKSPACE_DIR" ] && [ ! -d "$WORKSPACE_DIR" ]; then
    die "MuserQuest 工作目录不是目录：$WORKSPACE_DIR"
  fi
  if [ ! -d "$WORKSPACE_DIR" ]; then
    mkdir -p "$WORKSPACE_DIR/projects"
    echo "已创建 MuserQuest 顶层工作目录：$WORKSPACE_DIR"
    echo "项目目录：$WORKSPACE_DIR/projects（每个开发项目使用独立子目录）"
  else
    # Never replace an existing workspace; only add projects/ if empty.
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
  if [ "$OS" = "darwin" ] && [ -d "/Applications/Muse.app" ] && [ "$YES" -eq 0 ]; then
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

while [ $# -gt 0 ]; do
  case "$1" in
    --agent)
      [ $# -ge 2 ] || die "--agent 需要参数（codex|claude|gemini|opencode）。"
      AGENT="$2"; shift 2 ;;
    --agent=*) AGENT="${1#--agent=}"; shift ;;
    --daemon) DAEMON=1; shift ;;
    --yes) YES=1; shift ;;
    -h|--help)
      echo "用法：curl -fsSL https://muser.quest/install.sh | sh -s -- [--agent <worker>] [--daemon] [--yes]"
      exit 0 ;;
    *) die "未知参数：$1（支持 --agent <worker>、--daemon、--yes）" ;;
  esac
done

case "$AGENT" in
  ""|codex|claude|gemini|opencode) ;;
  *) die "Worker 只能是 codex|claude|gemini|opencode，收到：$AGENT" ;;
esac
case "$DAEMON" in
  0|1|true|false) ;;
  *) die "MUSERQUEST_DAEMON 只能是 0 或 1，收到：$DAEMON" ;;
esac
[ "$DAEMON" = "true" ] && DAEMON=1
[ "$DAEMON" = "false" ] && DAEMON=0

# Version is pinned by default; never silently install an unpinned "latest".
case "$VERSION" in
  *[!0-9A-Za-z.-]*|"") die "版本号不合法：$VERSION" ;;
  *..*) die "版本号不合法：$VERSION" ;;
esac

BASE="${BASE%/}"
case "$BASE" in
  https://*) ;;
  http://127.0.0.1*|http://localhost*)
    [ "${MUSERQUEST_ALLOW_HTTP:-0}" = "1" ] || \
      die "下载基址使用 http 需要显式设置 MUSERQUEST_ALLOW_HTTP=1（仅限本机测试）：$BASE" ;;
  *) die "下载基址必须使用 https：$BASE" ;;
esac

# --- Detect platform -------------------------------------------------------
OS_RAW="$(uname -s)"
ARCH_RAW="$(uname -m)"
case "$OS_RAW" in
  Darwin) OS="darwin" ;;
  Linux) OS="linux" ;;
  *) die "不支持的操作系统：${OS_RAW}。MuserQuest 支持 macOS、Linux 和 Windows（Windows 请用 PowerShell 一键脚本）。" ;;
esac
case "$ARCH_RAW" in
  arm64|aarch64) ARCH="arm64" ;;
  x86_64|amd64) ARCH="amd64" ;;
  *) die "不支持的 CPU 架构：${ARCH_RAW}（支持 arm64 和 x86_64）。" ;;
esac
if [ "$OS" = "darwin" ] && [ "$ARCH" != "arm64" ] && [ "$ARCH" != "amd64" ]; then
  die "不支持的 macOS 架构：${ARCH_RAW}。"
fi

ASSET="muserquest-$VERSION-$OS-$ARCH"
SUMS="SHA256SUMS-binaries-$VERSION.txt"
ASSET_URL="$BASE/v$VERSION/$ASSET"
SUMS_URL="$BASE/v$VERSION/$SUMS"

# --- Download tool ---------------------------------------------------------
if command -v curl >/dev/null 2>&1; then
  download() { curl -fsSL --proto '=https,http' -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  download() { wget -q -O "$2" "$1"; }
else
  die "未找到 curl 或 wget，无法下载。请先安装 curl 后重试。"
fi

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/muserquest-install.XXXXXX")"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

echo "正在下载 MuserQuest ${VERSION}（$OS/${ARCH}）…"
download "$SUMS_URL" "$TMP_DIR/$SUMS" || \
  die "下载校验和文件失败：$SUMS_URL
请检查网络连接后重试；若持续失败，请到 https://muser.quest 查看最新安装方式。"
download "$ASSET_URL" "$TMP_DIR/$ASSET" || \
  die "下载 MuserQuest 二进制失败：$ASSET_URL
请检查网络连接后重试；若持续失败，请到 https://muser.quest 查看最新安装方式。"

# --- Verify SHA256 (fail closed: nothing is installed on mismatch) ---------
EXPECTED="$(awk -v asset="$ASSET" '$2 == asset || $2 == "*" asset { print $1; exit }' "$TMP_DIR/$SUMS")"
[ -n "$EXPECTED" ] || die "校验和文件中没有 $ASSET 的记录，已中止安装（未安装任何文件）。"

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "$TMP_DIR/$ASSET" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "$TMP_DIR/$ASSET" | awk '{ print $1 }')"
else
  die "未找到 sha256sum 或 shasum，无法校验下载文件，已中止安装。"
fi

# Normalize to lowercase for comparison.
EXPECTED_LC="$(printf '%s' "$EXPECTED" | tr 'A-F' 'a-f')"
ACTUAL_LC="$(printf '%s' "$ACTUAL" | tr 'A-F' 'a-f')"
if [ "$EXPECTED_LC" != "$ACTUAL_LC" ]; then
  die "SHA256 校验失败，已中止安装（未安装任何文件）。
  期望：$EXPECTED_LC
  实际：$ACTUAL_LC
这可能意味着下载损坏或文件被篡改。请重新运行安装命令；若持续失败，请勿继续，并到 https://muser.quest 核对校验和。"
fi
echo "SHA256 校验通过。"

# --- Install ---------------------------------------------------------------
BIN_DIR="$HOME/.local/bin"
MUSERQUEST_HOME="${MUSERQUEST_HOME:-$HOME/.muserquest}"
APP_DIR="$MUSERQUEST_HOME/app"
mkdir -p "$BIN_DIR" "$MUSERQUEST_HOME"

# Migrate pre-rename configuration without deleting the old directory.
if [ -d "$HOME/.musecode" ] && [ ! -e "$MUSERQUEST_HOME/config.json" ]; then
  [ -f "$HOME/.musecode/config.json" ] && cp "$HOME/.musecode/config.json" "$MUSERQUEST_HOME/config.json"
  [ -f "$HOME/.musecode/projects.json" ] && cp "$HOME/.musecode/projects.json" "$MUSERQUEST_HOME/projects.json"
  echo "已迁移旧版配置到 ${MUSERQUEST_HOME}（旧目录保留未删）。"
fi
create_workspace
# Remove legacy Python-era files when upgrading from <=0.2.2.
# User configuration and projects are never touched.
rm -rf "$APP_DIR/bin" "$APP_DIR/tests"

# Atomic replace: stage inside the target directory, then rename over.
STAGED="$BIN_DIR/.muserquest.tmp.$$"
cp "$TMP_DIR/$ASSET" "$STAGED"
chmod +x "$STAGED"
mv -f "$STAGED" "$BIN_DIR/muserquest"

echo "MuserQuest $VERSION 已安装到：$BIN_DIR/muserquest"

case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *)
    echo "提示：$BIN_DIR 还不在 PATH 里，终端里直接敲 muserquest 会找不到命令。"
    echo "复制下面两行到终端运行一次即可修复（之后新开终端自动生效）："
    case "${SHELL:-}" in
      *zsh) RC="$HOME/.zshrc" ;;
      *bash) RC="$HOME/.bashrc" ;;
      *) if [ "$OS" = "darwin" ]; then RC="$HOME/.zshrc"; else RC="$HOME/.bashrc"; fi ;;
    esac
    echo "  echo 'export PATH=\"\$HOME/.local/bin:\$PATH\"' >> $RC"
    echo "  source $RC"
    ;;
esac

if ! command -v git >/dev/null 2>&1; then
  echo "提示：未检测到 Git。Git 是必需依赖（worktree 隔离靠它），请按官方渠道安装：https://git-scm.com/downloads"
  if [ "$OS" = "darwin" ]; then
    echo "  macOS 也可运行：xcode-select --install"
  else
    echo "  Linux 可用系统包管理器安装 git 包。"
  fi
  echo "  装好后运行 muserquest doctor 确认。"
fi

# --- Agent setup -----------------------------------------------------------
# With `curl | sh`, stdin is the script itself; read answers from /dev/tty.
if [ -n "$AGENT" ]; then
  "$BIN_DIR/muserquest" setup --agent "$AGENT" || \
    echo "提示：Agent 设置未完成，可稍后运行：muserquest setup --agent $AGENT"
elif [ "$YES" -eq 1 ]; then
  if [ -f "$MUSERQUEST_HOME/config.json" ]; then
    "$BIN_DIR/muserquest" doctor || true
  else
    "$BIN_DIR/muserquest" setup --agent codex || \
      echo "提示：Agent 设置未完成，可稍后运行：muserquest setup"
  fi
elif [ -r /dev/tty ]; then
  "$BIN_DIR/muserquest" setup </dev/tty || \
    echo "提示：Agent 设置未完成，可稍后运行：muserquest setup"
else
  echo "下一步：运行 muserquest setup 选择执行 Agent（Codex 或 Claude）。"
fi

muse_authorization_step

if [ "$DAEMON" -eq 1 ]; then
  "$BIN_DIR/muserquest" service install || \
    echo "提示：后台服务安装未完成，可手动运行：muserquest bridge daemon"
fi

echo
echo "下一步："
echo "1) muserquest doctor"
echo "2) muserquest init \"$WORKSPACE_DIR/projects/MyApp\""
echo "   创建项目时会列出 Worker 和模型供选择；未安装的内置 CLI 会自动安装。"
echo "3) 对 MuserQuest 说：/muserquest + 你的需求"
