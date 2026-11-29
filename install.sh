#!/bin/sh
# Installs the latest Lasagna release to ~/.local/bin/lasagna.
#
#   curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
#
# LASAGNA_VERSION=v0.1.0 picks a release; LASAGNA_BIN_DIR picks the folder.
# LASAGNA_RELEASES_URL points somewhere else than GitHub (for testing).
set -eu

repo="vaibhavkaul/lasagna"
bin_dir="${LASAGNA_BIN_DIR:-$HOME/.local/bin}"

case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) echo "lasagna: unsupported OS $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) echo "lasagna: unsupported CPU $(uname -m)" >&2; exit 1 ;;
esac

asset="lasagna-$os-$arch"
base="${LASAGNA_RELEASES_URL:-https://github.com/$repo/releases}"
if [ -n "${LASAGNA_VERSION:-}" ]; then
    url="$base/download/$LASAGNA_VERSION/$asset"
else
    url="$base/latest/download/$asset"
fi

mkdir -p "$bin_dir"
tmp="$(mktemp "$bin_dir/.lasagna.XXXXXX")"
trap 'rm -f "$tmp"' EXIT
echo "Downloading $url"
curl -fsSL "$url" -o "$tmp"
chmod +x "$tmp"
mv "$tmp" "$bin_dir/lasagna"
trap - EXIT

echo "Installed $("$bin_dir/lasagna" version) to $bin_dir/lasagna"
case ":$PATH:" in
    *":$bin_dir:"*) ;;
    *) echo "Add $bin_dir to your PATH, e.g. echo 'export PATH=\"$bin_dir:\$PATH\"' >> ~/.zshrc" ;;
esac
echo
echo "Next: cd into the folder that holds your repos and run: lasagna setup"
