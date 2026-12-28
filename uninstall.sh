#!/usr/bin/env bash
set -euo pipefail
MUSERQUEST_HOME="${MUSERQUEST_HOME:-$HOME/.muserquest}"
BIN_DIR="$HOME/.local/bin"
if [ -x "$BIN_DIR/muserquest" ]; then
  "$BIN_DIR/muserquest" service uninstall >/dev/null 2>&1 || true
fi
rm -f "$BIN_DIR/muserquest"
# Only the program directory is removed; user projects are never touched.
rm -rf "$MUSERQUEST_HOME/app"
if [ "${1:-}" = "--purge" ]; then
  rm -rf "$MUSERQUEST_HOME"
  echo "MuserQuest 已完全卸载（包括配置）。你的项目目录不受影响。"
else
  echo "MuserQuest 程序已卸载；配置保留在 $MUSERQUEST_HOME。完全删除请运行 uninstall.sh --purge。你的项目目录不受影响。"
fi
