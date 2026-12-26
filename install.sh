#!/bin/sh
# Install herdrkeys on macOS (ADR 0024):
#
#   curl -fsSL https://raw.githubusercontent.com/johnendean/herdrkeys/main/install.sh | sh
#
# Downloads the latest release's binary, installs it only if its SHA-256
# matches checksums.txt in the tagged commit -- which the release workflow
# refuses to publish without reproducing (ADR 0021) -- then runs its
# `install`, which puts it in ~/.local/bin, starts it at login and starts it
# now. Run it again to reinstall; `herdrkeys update` updates.
#
# HERDRKEYS_VERSION picks a release (0.2.3). For a mirror or for testing,
# HERDRKEYS_RELEASE_URL replaces the download base and HERDRKEYS_CHECKSUMS_URL
# the checksums file.
set -eu
repo="johnendean/herdrkeys"

fail() {
	echo "herdrkeys: $*" >&2
	exit 1
}

case "$(uname -s)" in
	Darwin) os=darwin ;;
	*) fail "unsupported system: $(uname -s) (herdrkeys supports macOS and Windows)" ;;
esac
case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) fail "unsupported architecture: $(uname -m)" ;;
esac
command -v curl >/dev/null 2>&1 || fail "curl is not installed"
asset="herdrkeys-$os-$arch"

if [ -n "${HERDRKEYS_VERSION-}" ]; then
	tag="v${HERDRKEYS_VERSION#v}"
elif [ -z "${HERDRKEYS_RELEASE_URL-}" ]; then
	# Where /releases/latest redirects names the tag: no API, no rate limit.
	latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest") ||
		fail "cannot find the latest release"
	tag=${latest##*/}
	case "$tag" in v*) ;; *) fail "cannot find the latest release (got $latest)" ;; esac
else
	tag=test
fi
base=${HERDRKEYS_RELEASE_URL:-https://github.com/$repo/releases/download/$tag}
sums=${HERDRKEYS_CHECKSUMS_URL:-https://raw.githubusercontent.com/$repo/$tag/checksums.txt}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
curl -fsSL --retry 3 -o "$tmp/checksums.txt" "$sums" || fail "cannot read the checksums: $sums"
want=$(awk -v a="$asset" '$2 == a { print $1 }' "$tmp/checksums.txt")
[ -n "$want" ] || fail "no checksum for $asset in $sums"

echo "herdrkeys: downloading $asset $tag"
curl -fsSL --retry 3 -o "$tmp/herdrkeys" "$base/$asset" || fail "download failed: $base/$asset"
if command -v shasum >/dev/null 2>&1; then
	got=$(shasum -a 256 "$tmp/herdrkeys" | awk '{ print $1 }')
elif command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$tmp/herdrkeys" | awk '{ print $1 }')
else
	fail "neither shasum nor sha256sum is installed"
fi
[ "$got" = "$want" ] || fail "checksum mismatch for $asset: expected $want, got $got; not installing"

chmod +x "$tmp/herdrkeys"
"$tmp/herdrkeys" install
