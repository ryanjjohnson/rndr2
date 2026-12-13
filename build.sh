#!/bin/sh
# build.sh — build rndr2.
#
#   sh build.sh           build ./rndr2 for this machine
#   sh build.sh release   cross-compile static binaries into dist/
#
# The version comes from RND2_VERSION, then git describe, then "dev", and
# is injected into the binary with -ldflags. Release builds are static
# (CGO_ENABLED=0) so they run on machines with nothing installed.

set -eu

cd "$(dirname "$0")"

GO="${GO:-go}"

if [ -n "${RND2_VERSION:-}" ]; then
	version="$RND2_VERSION"
else
	version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
fi

ldflags="-X main.version=$version -s -w"

build_one() {
	goos=$1
	goarch=$2
	goarm=$3
	name=$4
	ext=$5
	dir=$6
	rm -f "$dir/$name$ext"
	CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOARM="$goarm" \
		"$GO" build -trimpath -ldflags "$ldflags" -o "$dir/$name$ext" .
	echo "built $dir/$name$ext ($version)"
}

if [ "${1:-}" = release ]; then
	rm -rf dist
	mkdir -p dist
	build_one darwin arm64 "" rndr2-darwin-arm64 "" dist
	build_one darwin amd64 "" rndr2-darwin-amd64 "" dist
	build_one linux amd64 "" rndr2-linux-amd64 "" dist
	build_one linux arm64 "" rndr2-linux-arm64 "" dist
	build_one linux arm 7 rndr2-linux-armv7 "" dist
	build_one linux 386 "" rndr2-linux-386 "" dist
	build_one freebsd amd64 "" rndr2-freebsd-amd64 "" dist
	build_one windows amd64 "" rndr2-windows-amd64 ".exe" dist
	build_one windows arm64 "" rndr2-windows-arm64 ".exe" dist
	(
		cd dist
		if command -v sha256sum >/dev/null 2>&1; then
			sha256sum rndr2-* >SHA256SUMS.txt
		else
			shasum -a 256 rndr2-* >SHA256SUMS.txt
		fi
	)
	echo "wrote dist/SHA256SUMS.txt"
else
	build_one "$(go env GOOS)" "$(go env GOARCH)" "" rndr2 "" .
	./rndr2 --version
fi