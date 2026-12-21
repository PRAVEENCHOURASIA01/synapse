#!/bin/sh
set -eu

repo="${SYNAPSE_REPO:-PRAVEENCHOURASIA01/synapse}"
base_url="${SYNAPSE_DOWNLOAD_URL:-https://github.com/$repo/releases/latest/download}"
bin_dir="${SYNAPSE_INSTALL_DIR:-$HOME/.local/bin}"
from_source=no

for arg in "$@"; do
  case "$arg" in
    --from-source) from_source=yes ;;
    -h|--help)
      echo "Installs Synapse into $bin_dir."
      echo "  sh install.sh                 download the latest release"
      echo "  sh install.sh --from-source   build it from this folder with Go"
      exit 0
      ;;
    *) echo "Unknown option: $arg (try --help)" >&2; exit 2 ;;
  esac
done

say() {
  printf '%s\n' "$*"
}

fail() {
  printf '\nSynapse was not installed: %s\n' "$*" >&2
  exit 1
}

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "this installer is for macOS and Linux. On Windows, use install.ps1 as the README explains." ;;
esac

case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) fail "this computer's processor type ($(uname -m)) is not supported yet." ;;
esac
if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
  arch=arm64
fi

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t synapse)"
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM

download() {
  rm -f "$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --connect-timeout 20 -o "$2" "$1" || return 1
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1" || return 1
  else
    fail "neither curl nor wget is installed. Install one of them and try again."
  fi
  [ -s "$2" ]
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

build_from_source() {
  src="$(cd "$(dirname "$0")/.." 2>/dev/null && pwd || true)"
  if [ -z "$src" ] || [ ! -f "$src/go.mod" ]; then
    fail "to build from source, run this script from inside a copy of the Synapse code."
  fi
  if ! command -v go >/dev/null 2>&1; then
    fail "building from source needs Go (https://go.dev/dl/). Install it and try again."
  fi
  say "Building Synapse from $src ..."
  (cd "$src" && go build -trimpath -o "$tmp/synapse" .) || fail "the build failed; the messages above say why."
}

download_release() {
  archive="synapse_${os}_${arch}.tar.gz"
  say "Downloading Synapse for $os ($arch) ..."
  if ! download "$base_url/$archive" "$tmp/$archive"; then
    say ""
    say "Could not download $base_url/$archive"
    say "Check your internet connection. If you are installing from a private copy of the"
    say "repository, or no release has been published yet, build from source instead:"
    say "  sh scripts/install.sh --from-source"
    fail "the download failed."
  fi
  download "$base_url/checksums.txt" "$tmp/checksums.txt" || fail "could not download the checksum list. Try again."
  expected="$(awk -v f="$archive" '$2 == f || $2 == "*" f { print $1 }' "$tmp/checksums.txt")"
  actual="$(sha256 "$tmp/$archive")"
  if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
    fail "the downloaded file is damaged or incomplete. Try again."
  fi
  tar -xzf "$tmp/$archive" -C "$tmp" synapse || fail "could not unpack the download."
}

if [ "$from_source" = yes ]; then
  build_from_source
else
  download_release
fi

mkdir -p "$bin_dir" || fail "could not create $bin_dir."
cp "$tmp/synapse" "$bin_dir/.synapse.new" || fail "could not write to $bin_dir."
chmod 755 "$bin_dir/.synapse.new"
mv -f "$bin_dir/.synapse.new" "$bin_dir/synapse" || fail "could not replace $bin_dir/synapse."

if ! version="$("$bin_dir/synapse" --version 2>&1)"; then
  fail "the installed program does not start on this computer: $version"
fi
say "Installed $version to $bin_dir/synapse"

case ":$PATH:" in
  *":$bin_dir:"*)
    say ""
    say "Done. Start it by typing:  synapse"
    exit 0
    ;;
esac

shell_name="$(basename "${SHELL:-sh}")"
case "$shell_name" in
  zsh)
    rc="${ZDOTDIR:-$HOME}/.zshrc"
    line="export PATH=\"$bin_dir:\$PATH\""
    ;;
  bash)
    if [ "$os" = darwin ]; then rc="$HOME/.bash_profile"; else rc="$HOME/.bashrc"; fi
    line="export PATH=\"$bin_dir:\$PATH\""
    ;;
  fish)
    rc="$HOME/.config/fish/config.fish"
    line="set -gx PATH \"$bin_dir\" \$PATH"
    ;;
  *)
    rc="$HOME/.profile"
    line="export PATH=\"$bin_dir:\$PATH\""
    ;;
esac

if [ -f "$rc" ] && grep -qsF "$bin_dir" "$rc"; then
  say ""
  say "Done. Open a new terminal window, then type:  synapse"
  exit 0
fi

mkdir -p "$(dirname "$rc")"
if printf '\n# Added by the Synapse installer\n%s\n' "$line" >> "$rc"; then
  say "Added $bin_dir to your PATH in $rc"
  say ""
  say "Done. Open a new terminal window, then type:  synapse"
else
  say ""
  say "Done, but $bin_dir is not on your PATH. Start Synapse with:"
  say "  $bin_dir/synapse"
fi
