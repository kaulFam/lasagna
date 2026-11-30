#!/bin/sh
# Installs the latest Lasagna release to ~/.local/bin/lasagna.
#
#   curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
#
# Then, when a person is at a terminal, it offers to run `lasagna setup` in
# the current folder, which finds the repos, checks logins and tools and
# writes the config.
#
# LASAGNA_VERSION=v0.1.0 picks a release; LASAGNA_BIN_DIR picks the folder.
# LASAGNA_RELEASES_URL points somewhere else than GitHub (for testing), and
# LASAGNA_INSTALL_TTY names the file the setup question is answered from
# (tests use it in place of /dev/tty).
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
if ! curl -fsSL "$url" -o "$tmp"; then
    if [ -n "${LASAGNA_VERSION:-}" ]; then
        echo "lasagna: release $LASAGNA_VERSION has no $asset (see $base)" >&2
    else
        echo "lasagna: no published release has $asset yet (see $base)" >&2
    fi
    exit 1
fi
chmod +x "$tmp"
mv "$tmp" "$bin_dir/lasagna"
trap - EXIT

echo "Installed $("$bin_dir/lasagna" version) to $bin_dir/lasagna"

on_path=yes
case ":$PATH:" in
    *":$bin_dir:"*) ;;
    *)
        on_path=no
        case "${SHELL:-}" in
            */zsh) rc="$HOME/.zshrc" ;;
            */bash) rc="$HOME/.bashrc" ;;
            *) rc="your shell's startup file" ;;
        esac
        echo
        echo "$bin_dir is not on your PATH. Add it with:"
        echo "  echo 'export PATH=\"$bin_dir:\$PATH\"' >> $rc"
        ;;
esac

state="${LASAGNA_HOME:-$HOME/.lasagna}"
# Installing over a running Lasagna restarts its daemon and its own panes on
# the new binary. Agents keep running.
if [ -f "$state/daemon.pid" ] && kill -0 "$(cat "$state/daemon.pid" 2>/dev/null)" 2>/dev/null; then
    echo
    echo "Restarting Lasagna's daemon and panes on the new binary (agents keep running)..."
    if ! "$bin_dir/lasagna" update --restart-only; then
        echo "lasagna: the restart didn't finish; run: lasagna update --restart-only" >&2
    fi
fi

# Already set up: nothing to ask.
if [ -f "$state/config.yaml" ]; then
    echo
    echo "Already set up ($state/config.yaml). Start Lasagna with: lasagna"
    exit 0
fi

# Offer setup when a person is at a terminal. Under `curl | sh` the script
# itself is stdin, so the answer (and setup's own questions) come from
# /dev/tty.
tty_in="${LASAGNA_INSTALL_TTY:-}"
if [ -z "$tty_in" ] && [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
    tty_in=/dev/tty
fi
next="cd into the folder that holds your repos and run: lasagna setup"
if [ -z "$tty_in" ]; then
    echo
    echo "Next: $next"
    exit 0
fi
echo
printf "Run lasagna setup now in %s? [Y/n] " "$(pwd)"
# Opened once, so setup goes on reading where the answer stopped.
exec 3<"$tty_in"
answer=""
read -r answer <&3 || true
case "$answer" in
    [nN]*)
        echo "Next: $next"
        ;;
    *)
        "$bin_dir/lasagna" setup <&3
        if [ "$on_path" = no ]; then
            echo "Once $bin_dir is on your PATH, start Lasagna with: lasagna"
        fi
        ;;
esac
