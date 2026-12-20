#!/usr/bin/env bash
# The release's build steps, shared by release.yml and the dry run in ci.yml,
# so a mistake here shows on main before a tag is pushed.
#
#   release-build.sh notes VERSION FILE   write CHANGELOG.md's section for VERSION to FILE
#   release-build.sh build VERSION DIR    build the programs into DIR, with the
#                                         installers, licences and SHA256SUMS
set -euo pipefail

notes() {
	local version=$1 out=$2
	awk -v v="$version" '
		/^## / { if (found) exit; split($0, w, " "); if (w[2] == v) { found = 1; next } }
		found { print }
	' CHANGELOG.md >"$out"
	if ! grep -q '[^[:space:]]' "$out"; then
		echo "::error::CHANGELOG.md has no section for $version"
		exit 1
	fi
}

build() {
	local version=$1 dir=$2
	export CGO_ENABLED=0
	mkdir "$dir"
	one() {
		GOOS=$1 GOARCH=$2 go build -trimpath \
			-ldflags "-s -w -X main.version=$version" -o "$dir/$3" .
	}
	one windows amd64 sphr-windows-amd64.exe
	one darwin arm64 sphr-macos-arm64
	one linux amd64 sphr-linux-amd64
	# The installers ride with the binaries, so .../latest/download/install.sh
	# always installs files from the same release. The licences go with
	# the binaries they cover.
	cp install.sh install.ps1 LICENSE THIRD_PARTY_NOTICES "$dir/"
	(cd "$dir" && sha256sum sphr-* install.sh install.ps1 LICENSE THIRD_PARTY_NOTICES >SHA256SUMS)
}

case "${1:-}" in
notes | build)
	[ $# -eq 3 ] || { echo "usage: $0 notes|build VERSION FILE|DIR" >&2; exit 2; }
	"$@"
	;;
*)
	echo "usage: $0 notes|build VERSION FILE|DIR" >&2
	exit 2
	;;
esac
