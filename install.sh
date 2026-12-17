#!/bin/sh
# Installs the stack-atlas CLI by downloading a prebuilt binary from the
# repository's "latest" GitHub Release (a rolling build from main, not a
# versioned release) and verifying it against the published checksums.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/ketilaa/stack-atlas/main/install.sh | sh
#
# Review this script before piping it into a shell, as with any installer
# fetched over the network. Environment overrides:
#   STACK_ATLAS_VERSION    release tag to install from (default: latest)
#   STACK_ATLAS_INSTALL_DIR  directory to install the binary into

set -eu

repo="ketilaa/stack-atlas"
bin_name="stack-atlas"
tag="${STACK_ATLAS_VERSION:-latest}"

log() { echo "install.sh: $*" >&2; }
die() {
	log "error: $*"
	exit 1
}

fetch() {
	url="$1"
	out="$2"
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL "$url" -o "$out"
	elif command -v wget >/dev/null 2>&1; then
		wget -q "$url" -O "$out"
	else
		die "curl or wget is required"
	fi
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		die "sha256sum or shasum is required to verify the download"
	fi
}

detect_goos() {
	case "$(uname -s)" in
	Linux) echo linux ;;
	Darwin) echo darwin ;;
	*) die "unsupported OS: $(uname -s) (stack-atlas publishes linux and darwin binaries only)" ;;
	esac
}

detect_goarch() {
	case "$(uname -m)" in
	x86_64 | amd64) echo amd64 ;;
	arm64 | aarch64) echo arm64 ;;
	*) die "unsupported architecture: $(uname -m)" ;;
	esac
}

goos="$(detect_goos)"
goarch="$(detect_goarch)"
asset="${bin_name}_${goos}_${goarch}.tar.gz"
base_url="https://github.com/${repo}/releases/download/${tag}"

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT INT TERM

log "downloading ${asset} (${tag})"
fetch "${base_url}/${asset}" "${tmpdir}/${asset}"
fetch "${base_url}/checksums.txt" "${tmpdir}/checksums.txt"

log "verifying checksum"
checksum_line="$(grep -F "$asset" "${tmpdir}/checksums.txt" | tail -n1)"
[ -n "$checksum_line" ] || die "no checksum entry found for ${asset} in checksums.txt"
expected="$(printf '%s' "$checksum_line" | awk '{print $1}')"
actual="$(sha256_of "${tmpdir}/${asset}")"
if [ "$expected" != "$actual" ]; then
	die "checksum mismatch for ${asset} (expected ${expected}, got ${actual})"
fi

log "extracting"
tar -C "$tmpdir" -xzf "${tmpdir}/${asset}"

extracted_dir="${tmpdir}/${bin_name}_${goos}_${goarch}"
[ -x "${extracted_dir}/${bin_name}" ] || die "expected binary not found after extraction"

# Never elevates privileges: /usr/local/bin is only used if it is already
# writable by the current user. Otherwise this falls back to a per-user
# directory rather than prompting for sudo inside a piped script.
install_dir="${STACK_ATLAS_INSTALL_DIR:-}"
if [ -z "$install_dir" ]; then
	if [ -w "/usr/local/bin" ]; then
		install_dir="/usr/local/bin"
	else
		install_dir="${HOME}/.local/bin"
		log "/usr/local/bin is not writable; installing to ${install_dir} instead (no sudo will be used)"
	fi
fi
mkdir -p "$install_dir"

cp "${extracted_dir}/${bin_name}" "${install_dir}/${bin_name}"
chmod +x "${install_dir}/${bin_name}"

log "installed ${bin_name} to ${install_dir}/${bin_name}"

case ":${PATH}:" in
*":${install_dir}:"*) ;;
*)
	log "note: ${install_dir} is not on your PATH. Add it with:"
	log "  export PATH=\"${install_dir}:\$PATH\""
	;;
esac
