#!/usr/bin/env bash
set -euo pipefail

# TNT CLI installer/updater - Unix (Linux, macOS, WSL, Git Bash)
# curl -fsSL https://github.com/linanwanttodo/TNT/releases/latest/download/install.sh | bash
#
# Installs the prebuilt Go CLI from GitHub Releases into ~/.tnt/cli, links
# ~/.local/bin/tnt, and copies the release's .tnt payload (skills/use-tnt and
# manual/) into ~/.tnt while keeping config, sessions and settings untouched.

GITHUB_REPO="linanwanttodo/TNT"
CLI_COMMAND="tnt"
TNT_HOME="${TNT_GLOBAL_DIR:-$HOME/.tnt}"
INSTALL_DIR="${TNT_CLI_HOME:-$TNT_HOME/cli}"
BIN_DIR="${TNT_CLI_BIN_DIR:-$HOME/.local/bin}"
LEGACY_INSTALL_DIR="$HOME/.local/share/tnt-cli"
NETWORK_TIMEOUT=60

if [ -t 1 ] && [ "$(tput colors 2>/dev/null || echo 0)" -ge 8 ]; then
    RED='\033[0;31m' GREEN='\033[0;32m' YELLOW='\033[1;33m'
    BLUE='\033[0;34m' BOLD='\033[1m' NC='\033[0m'
else
    RED='' GREEN='' YELLOW='' BLUE='' BOLD='' NC=''
fi

info()    { printf "${BLUE}==>${NC} ${BOLD}%s${NC}\n" "$1"; }
success() { printf "${GREEN}==>${NC} %s\n" "$1"; }
warn()    { printf "${YELLOW}==> Warning:${NC} %s\n" "$1"; }
error()   { printf "${RED}==> Error:${NC} %s\n" "$1" >&2; exit 1; }

cleanup() {
    local exit_code=$?
    if [ $exit_code -ne 0 ] && [ -n "${TMP_TARBALL:-}" ] && [ -f "$TMP_TARBALL" ]; then
        rm -f "$TMP_TARBALL"
    fi
    exit $exit_code
}
trap cleanup EXIT

PLATFORM=""
ARCH=""
ASSET_PLATFORM=""
SHELL_PROFILE=""
SHELL_TYPE=""

check_dependencies() {
    local missing_deps=()
    if ! command -v curl &>/dev/null && ! command -v wget &>/dev/null; then
        missing_deps+=("curl or wget")
    fi
    if ! command -v tar &>/dev/null; then
        missing_deps+=("tar")
    fi
    if [ ${#missing_deps[@]} -gt 0 ]; then
        error "Missing required dependencies: ${missing_deps[*]}. Please install them first."
    fi
}

download() {
    local url="$1"
    local output="${2:-}"
    if command -v curl &>/dev/null; then
        if [ -n "$output" ]; then
            curl -fsSL --connect-timeout "$NETWORK_TIMEOUT" --max-time $((NETWORK_TIMEOUT * 3)) -o "$output" "$url"
        else
            curl -fsSL --connect-timeout "$NETWORK_TIMEOUT" --max-time $((NETWORK_TIMEOUT * 3)) "$url"
        fi
    elif command -v wget &>/dev/null; then
        if [ -n "$output" ]; then
            wget -q --timeout="$NETWORK_TIMEOUT" -O "$output" "$url"
        else
            wget -q --timeout="$NETWORK_TIMEOUT" -O - "$url"
        fi
    else
        error "Neither curl nor wget found. Please install one of them."
    fi
}

detect_platform() {
    local os arch
    os="$(uname -s)"
    arch="$(uname -m)"
    case "$os" in
        Linux*)                          PLATFORM="linux" ;;
        Darwin*)                         PLATFORM="darwin" ;;
        MINGW*|MSYS*|CYGWIN*|Windows_NT) PLATFORM="windows" ;;
        *)                               error "Unsupported OS: $os. Use install.ps1 for Windows." ;;
    esac
    case "$arch" in
        x86_64|amd64)  ARCH="x64" ;;
        arm64|aarch64) ARCH="arm64" ;;
        armv7l)        ARCH="armv7l" ;;
        i386|i686)     error "32-bit systems are not supported" ;;
        *)             error "Unsupported architecture: $arch" ;;
    esac
    case "$PLATFORM" in
        windows) ASSET_PLATFORM="win32" ;;
        *)       ASSET_PLATFORM="$PLATFORM" ;;
    esac
    info "Detected platform: $PLATFORM-$ARCH"
}

detect_shell_profile() {
    local current_shell
    current_shell="$(basename "${SHELL:-/bin/bash}")"
    SHELL_TYPE="$current_shell"
    case "$current_shell" in
        zsh)  SHELL_PROFILE="$HOME/.zshrc" ;;
        bash)
            if [ "$PLATFORM" = "darwin" ]; then
                SHELL_PROFILE="$HOME/.bash_profile"
            else
                SHELL_PROFILE="$HOME/.bashrc"
            fi
            ;;
        fish)
            SHELL_PROFILE="$HOME/.config/fish/config.fish"
            mkdir -p "$HOME/.config/fish"
            ;;
        *)
            for f in "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.profile"; do
                [ -f "$f" ] && SHELL_PROFILE="$f" && break
            done
            [ -z "$SHELL_PROFILE" ] && SHELL_PROFILE="$HOME/.bashrc"
            ;;
    esac
    touch "$SHELL_PROFILE"
    info "Using shell profile: $SHELL_PROFILE"
}

add_to_profile() {
    local line="$1" check="$2"
    grep -q "$check" "$SHELL_PROFILE" 2>/dev/null || echo "$line" >> "$SHELL_PROFILE"
}

resolve_version() {
    if [ -n "${TNT_VERSION:-}" ]; then
        VERSION="${TNT_VERSION#v}"
        info "Installing TNT CLI v$VERSION (requested)"
        return
    fi
    local tag
    tag="$(download "https://api.github.com/repos/$GITHUB_REPO/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1)"
    if [ -z "$tag" ]; then
        local page
        page="$(download "https://github.com/$GITHUB_REPO/releases/latest" || true)"
        tag="$(printf '%s' "$page" | grep -o 'releases/tag/v[0-9][^"<]*' | head -n1 | sed 's#releases/tag/##')"
    fi
    [ -n "$tag" ] || error "Could not determine the latest release. Set TNT_VERSION and retry."
    VERSION="${tag#v}"
    info "Latest release: v$VERSION"
}

verify_checksum() {
    local url="$1"
    local tarball="$2"
    local sums_tmp expected actual
    sums_tmp="$(mktemp /tmp/tnt-cli-sums-XXXXXX)"
    if ! download "$url.sha256" "$sums_tmp" 2>/dev/null; then
        rm -f "$sums_tmp"
        warn "No checksum published for $(basename "$tarball"); skipping verification."
        return 0
    fi
    expected="$(awk 'NR==1 {print $1}' "$sums_tmp")"
    rm -f "$sums_tmp"
    if [ -z "$expected" ]; then
        warn "Published checksum is empty; skipping verification."
        return 0
    fi
    if command -v sha256sum &>/dev/null; then
        actual="$(sha256sum "$tarball" | awk '{print $1}')"
    elif command -v shasum &>/dev/null; then
        actual="$(shasum -a 256 "$tarball" | awk '{print $1}')"
    elif command -v openssl &>/dev/null; then
        actual="$(openssl dgst -sha256 "$tarball" | sed 's/.*= //')"
    else
        warn "No SHA-256 tool found; skipping checksum verification."
        return 0
    fi
    if [ "$actual" != "$expected" ]; then
        error "Checksum mismatch for $(basename "$tarball")."
    fi
    success "Checksum verified."
}

install_payload() {
    local payload="$INSTALL_DIR/package/.tnt"
    if [ ! -d "$payload" ]; then
        warn "Release archive has no .tnt payload; skills and manual were not installed."
        return 0
    fi
    mkdir -p "$TNT_HOME"
    cp -R "$payload/." "$TNT_HOME/"
    success "Installed .tnt payload (skills and manual) to $TNT_HOME"
}

install_cli() {
    info "Installing TNT CLI v$VERSION from GitHub Releases..."
    local asset="tnt-cli-v${VERSION}-${ASSET_PLATFORM}-${ARCH}.tar.gz"
    local base="${TNT_RELEASE_BASE_URL:-https://github.com/$GITHUB_REPO/releases/download/v$VERSION}"
    local url="$base/$asset"
    TMP_TARBALL="$(mktemp /tmp/tnt-cli-XXXXXX.tar.gz)"
    if ! download "$url" "$TMP_TARBALL"; then
        error "No downloadable asset for $PLATFORM-$ARCH in v$VERSION."
    fi
    verify_checksum "$url" "$TMP_TARBALL"
    rm -rf "$INSTALL_DIR"
    mkdir -p "$INSTALL_DIR"
    tar -xzf "$TMP_TARBALL" -C "$INSTALL_DIR"
    rm -f "$TMP_TARBALL"
    TMP_TARBALL=""
    local bin="$INSTALL_DIR/package/bin/$CLI_COMMAND"
    if [ ! -f "$bin" ]; then
        error "The downloaded archive did not contain bin/$CLI_COMMAND"
    fi
    chmod +x "$bin"
    mkdir -p "$BIN_DIR"
    ln -sfn "$bin" "$BIN_DIR/$CLI_COMMAND"
    case ":$PATH:" in
        *":$BIN_DIR:"*) ;;
        *) export PATH="$BIN_DIR:$PATH" ;;
    esac
    add_to_profile "export PATH=\"$BIN_DIR:\$PATH\"" "$BIN_DIR"
    install_payload
    if ! "$bin" --version >/dev/null; then
        error "Installed binary failed to run: $bin --version"
    fi
    success "TNT CLI v$VERSION installed to $INSTALL_DIR"
    if [ -d "$LEGACY_INSTALL_DIR" ]; then
        rm -rf "$LEGACY_INSTALL_DIR"
        info "Removed the previous install at $LEGACY_INSTALL_DIR"
    fi
}

finalize() {
    echo ""
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    success "TNT CLI installation complete!"
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo ""
    if command -v "$CLI_COMMAND" &>/dev/null; then
        success "Ready! Run: $CLI_COMMAND --help"
    else
        printf "Run ${BOLD}source %s${NC} or open a new terminal\n" "$SHELL_PROFILE"
        printf "Then: ${BOLD}%s --help${NC}\n" "$CLI_COMMAND"
    fi
    echo ""
}

main() {
    echo ""
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    printf "${BOLD}           TNT CLI Installer${NC}\n"
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo ""
    check_dependencies
    detect_platform
    detect_shell_profile
    resolve_version
    install_cli
    finalize
}

if [[ "${BASH_SOURCE[0]:-}" == "${0}" ]] || [ -z "${BASH_SOURCE[0]:-}" ]; then
    main "$@"
fi
