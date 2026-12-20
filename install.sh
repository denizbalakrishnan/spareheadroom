#!/bin/sh
# Installs spareheadroom for the current user on macOS (Apple Silicon) or Linux (x86-64).
#
#   curl -fsSL https://github.com/denizbalakrishnan/spareheadroom/releases/latest/download/install.sh | sh
#
# What it changes: it puts the sphr program in ~/.local/bin, adds one line
# marked "# added by the spareheadroom installer" to your shell's startup file
# if that folder is not already on your PATH, and runs `sphr setup`, which
# downloads llama.cpp into spareheadroom's own folder. It never asks for sudo.
# Running it again upgrades spareheadroom. INSTALL.md explains every step and
# how to undo them.
#
# Optional settings, given as environment variables (put them before `sh`):
#   SPHR_VERSION=v0.1.1      install that release instead of the latest
#   SPHR_INSTALL_DIR=DIR     put the program in DIR instead of ~/.local/bin
#   SPHR_NO_MODIFY_PATH=1    leave your shell's startup files alone
#   SPHR_NO_SETUP=1          skip `sphr setup`
#   SPHR_DOWNLOAD_BASE=URL   take the release files from this web address
#                            or local folder (for mirrors and tests)

# Everything is inside main, called on the last line, so a download cut off
# halfway runs nothing.
set -eu

REPO=https://github.com/denizbalakrishnan/spareheadroom
MARK="# added by the spareheadroom installer"

say() { printf '%s\n' "$*"; }
fail() {
	printf '\nspareheadroom was not installed: %s\n' "$*" >&2
	exit 1
}

pick_asset() {
	os=$(uname -s)
	arch=$(uname -m)
	case "$os" in
	Darwin)
		# A terminal running under Rosetta reports x86_64 on an Apple Silicon Mac.
		if [ "$arch" = arm64 ] || [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
			ASSET=sphr-macos-arm64
			SYSTEM="macOS on Apple Silicon"
		else
			fail "this is an Intel Mac, and spareheadroom's releases are built for Apple Silicon Macs only. You can build it from source instead: see $REPO#build-from-source"
		fi
		;;
	Linux)
		case "$arch" in
		x86_64 | amd64)
			ASSET=sphr-linux-amd64
			SYSTEM="Linux on x86-64"
			;;
		*) fail "there is no release file for Linux on $arch. You can build it from source instead: see $REPO#build-from-source" ;;
		esac
		;;
	MINGW* | MSYS* | CYGWIN*)
		fail "this looks like Windows. Run this in PowerShell instead: irm $REPO/releases/latest/download/install.ps1 | iex"
		;;
	*) fail "there is no release file for $os. You can build it from source instead: see $REPO#build-from-source" ;;
	esac
}

# fetch NAME DEST copies one release file from a web address or a local folder.
fetch() {
	if [ -d "$BASE" ]; then
		[ -f "$BASE/$1" ] || fail "$BASE has no file named $1."
		cp "$BASE/$1" "$2"
	elif command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 2 -o "$2" "$BASE/$1" || fail "could not download $BASE/$1. Check your internet connection and try again."
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$BASE/$1" || fail "could not download $BASE/$1. Check your internet connection and try again."
	else
		fail "neither curl nor wget is installed, so nothing can be downloaded."
	fi
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d' ' -f1
	elif command -v openssl >/dev/null 2>&1; then
		openssl dgst -sha256 "$1" | sed 's/.*= *//'
	else
		fail "no SHA-256 tool (sha256sum, shasum or openssl) was found, so the download cannot be checked."
	fi
}

# profile_file names the startup file of the user's login shell, the one a new
# terminal reads.
profile_file() {
	case "${SHELL:-}" in
	*/zsh) say "${ZDOTDIR:-$HOME}/.zshrc" ;;
	*/bash) if [ "$(uname -s)" = Darwin ]; then say "$HOME/.bash_profile"; else say "$HOME/.bashrc"; fi ;;
	*/fish) say "$HOME/.config/fish/config.fish" ;;
	*) say "$HOME/.profile" ;;
	esac
}

add_to_path() {
	case ":$PATH:" in
	*":$DIR:"*) return 0 ;;
	esac
	if [ "${SPHR_NO_MODIFY_PATH:-}" = 1 ]; then
		say "   $DIR is not on your PATH, and SPHR_NO_MODIFY_PATH=1 says to leave it so."
		say "   Run sphr as $DIR/sphr, or add that folder to your PATH yourself."
		return 0
	fi
	file=$(profile_file)
	if [ -f "$file" ] && grep -qF "$MARK" "$file"; then
		say "   $file already has spareheadroom's PATH line."
	else
		case "$file" in
		*.fish) line="fish_add_path \"$DIR\" $MARK" ;;
		*) line="export PATH=\"$DIR:\$PATH\" $MARK" ;;
		esac
		mkdir -p "$(dirname "$file")"
		printf '\n%s\n' "$line" >>"$file"
		say "   Added this line to the end of $file, so that new terminals find sphr:"
		say "     $line"
	fi
	PATH_CHANGED=1
}

main() {
	if [ -n "${SPHR_DOWNLOAD_BASE:-}" ]; then
		BASE=${SPHR_DOWNLOAD_BASE%/}
	elif [ -n "${SPHR_VERSION:-}" ]; then
		v=$SPHR_VERSION
		case "$v" in v*) ;; *) v="v$v" ;; esac
		BASE="$REPO/releases/download/$v"
	else
		BASE="$REPO/releases/latest/download"
	fi
	DIR=${SPHR_INSTALL_DIR:-$HOME/.local/bin}
	PATH_CHANGED=0

	say "Installing spareheadroom for this user only. Nothing here needs sudo."
	pick_asset
	say "1. This computer runs $SYSTEM, so the file to get is $ASSET."

	TMP=$(mktemp -d 2>/dev/null || mktemp -d -t spareheadroom)
	trap 'rm -rf "$TMP"' EXIT
	trap 'exit 1' INT TERM

	say "2. Downloading $ASSET and its checksum list, SHA256SUMS, from $BASE"
	fetch "$ASSET" "$TMP/$ASSET"
	fetch SHA256SUMS "$TMP/SHA256SUMS"

	say "3. Checking that the file's SHA-256 fingerprint matches the one published with it."
	want=$(awk -v n="$ASSET" '$2 == n || $2 == "*" n { print $1; exit }' "$TMP/SHA256SUMS")
	[ -n "$want" ] || fail "SHA256SUMS does not list $ASSET."
	got=$(sha256_of "$TMP/$ASSET")
	if [ "$(say "$got" | tr 'A-F' 'a-f')" != "$(say "$want" | tr 'A-F' 'a-f')" ]; then
		fail "$ASSET does not match its published fingerprint, so it was damaged or altered on the way. Nothing was changed. Try again later, and report it at $REPO/issues if it keeps happening."
	fi
	say "   It matches."
	chmod 755 "$TMP/$ASSET"
	ver=$("$TMP/$ASSET" version </dev/null) || fail "the downloaded program does not run on this computer. Nothing was changed."

	say "4. Putting the program at $DIR/sphr"
	mkdir -p "$DIR"
	# Copy beside the old program, then rename over it: a running sphr
	# keeps working, and the new one appears in one step.
	cp "$TMP/$ASSET" "$DIR/.sphr.new"
	mv -f "$DIR/.sphr.new" "$DIR/sphr"
	say "   Installed: $(say "$ver" | head -n 1)"

	say "5. Making sure your terminal can find sphr."
	add_to_path
	case ":$PATH:" in
	*":$DIR:"*) say "   $DIR is already on your PATH." ;;
	esac

	if [ "${SPHR_NO_SETUP:-}" = 1 ]; then
		say "6. Skipping sphr setup, because SPHR_NO_SETUP=1. Run it yourself before using spareheadroom: sphr setup"
	else
		say "6. Running sphr setup. It downloads the llama.cpp build spareheadroom is tested with into spareheadroom's own"
		say "   folder and checks it: about 16 MB on a Mac; on Linux it prints each file's size as it goes."
		"$DIR/sphr" setup </dev/null || fail "spareheadroom itself is installed at $DIR/sphr, but sphr setup did not finish. Fix the problem it printed above, then run: sphr setup"
	fi

	say ""
	say "spareheadroom is installed."
	if [ "$PATH_CHANGED" = 1 ]; then
		say "Open a new terminal window first, so that the sphr command is found."
	fi
	cat <<'EOF'

Next, on each computer that helps (a worker), start it and leave it running:
  sphr worker -listen 0.0.0.0:50052 -cache -secret
-secret encrypts the link and lets in only a host that has this worker's
secret. The first time, the worker prints a line that ends with the secret.
Copy that line now: later starts print it without the secret.

On the computer you sit at (the host), with a model file in .gguf format:
  sphr init path/to/model.gguf
Paste each worker's line between the [ ] of "workers" in sphr.json, then:
  sphr start
EOF
}

main "$@"
