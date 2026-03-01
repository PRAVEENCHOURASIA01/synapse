#!/usr/bin/env bash
# Detect system RAM in GB and print to stdout.
# Used by install.sh and the Go config package.

set -euo pipefail

detect_linux() {
  local kb
  kb=$(grep MemTotal /proc/meminfo | awk '{print $2}')
  echo $(( kb / 1024 / 1024 ))
}

detect_macos() {
  local bytes
  bytes=$(sysctl -n hw.memsize 2>/dev/null || echo 0)
  echo $(( bytes / 1024 / 1024 / 1024 ))
}

case "$(uname -s)" in
  Linux*)   detect_linux ;;
  Darwin*)  detect_macos ;;
  *)
    echo "0"
    exit 0
    ;;
esac