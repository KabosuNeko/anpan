#!/usr/bin/env bash
set -euo pipefail

REPO="KabosuNeko/anpan"
BIN_NAME="anpan"
INSTALL_DIR="${ANPAN_INSTALL_DIR:-$HOME/.local/bin}"

detect_platform() {
  local os arch
  os="$(uname -s | tr '[:upper:]' '[:lower:]')"
  arch="$(uname -m)"

  case "$os" in
    linux) os="linux" ;;
    darwin) os="darwin" ;;
    *) echo "Unsupported OS: $os" >&2; exit 1 ;;
  esac

  case "$arch" in
    x86_64|amd64) arch="amd64" ;;
    arm64|aarch64) arch="arm64" ;;
    *) echo "Unsupported architecture: $arch" >&2; exit 1 ;;
  esac

  echo "anpan-${os}-${arch}.tar.gz"
}

ASSET="$(detect_platform)"
DOWNLOAD_URL="https://github.com/$REPO/releases/latest/download/$ASSET"

TMP_DIR="$(mktemp -d)"
cleanup() { rm -rf "$TMP_DIR"; }
trap cleanup EXIT

echo "→ Downloading $BIN_NAME ($ASSET) ..."
ARCHIVE="$TMP_DIR/$ASSET"
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$1" -o "$2"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$2" "$1"
  else
    echo "Error: curl or wget is required." >&2
    exit 1
  fi
}
fetch "$DOWNLOAD_URL" "$ARCHIVE"
fetch "https://github.com/$REPO/releases/latest/download/sha256sums.txt" "$TMP_DIR/sha256sums.txt"

echo "→ Verifying checksum ..."
EXPECTED="$(awk -v f="$ASSET" '$2 == f || $2 == "*" f { print $1 }' "$TMP_DIR/sha256sums.txt")"
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "$ARCHIVE" | cut -d' ' -f1)"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "$ARCHIVE" | cut -d' ' -f1)"
else
  echo "Error: sha256sum or shasum is required to verify the download." >&2
  exit 1
fi
if [ -z "$EXPECTED" ] || [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "Error: checksum mismatch for $ASSET, nothing was installed." >&2
  exit 1
fi

echo "→ Extracting $ASSET ..."
tar -xzf "$ARCHIVE" -C "$TMP_DIR"

mkdir -p "$INSTALL_DIR"
INSTALL_PATH="$INSTALL_DIR/$BIN_NAME"
mv "$TMP_DIR/$BIN_NAME" "$INSTALL_PATH"
chmod +x "$INSTALL_PATH"

echo "✓ Installed $BIN_NAME to $INSTALL_PATH"

# Install Desktop Entry & Icon on Linux
if [ "$(uname -s)" = "Linux" ]; then
  if [ -f "$TMP_DIR/assets/anpan.desktop" ]; then
    mkdir -p "$HOME/.local/share/applications"
    cp "$TMP_DIR/assets/anpan.desktop" "$HOME/.local/share/applications/anpan.desktop"
  fi
  if [ -f "$TMP_DIR/assets/anpan.png" ]; then
    mkdir -p "$HOME/.local/share/icons/hicolor/256x256/apps" "$HOME/.local/share/pixmaps"
    cp "$TMP_DIR/assets/anpan.png" "$HOME/.local/share/icons/hicolor/256x256/apps/anpan.png"
    cp "$TMP_DIR/assets/anpan.png" "$HOME/.local/share/pixmaps/anpan.png"
  fi
  if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$HOME/.local/share/applications" 2>/dev/null || true
  fi
fi

if ! echo "$PATH" | tr ':' '\n' | grep -qx "$INSTALL_DIR"; then
  echo ""
  PROFILE=""
  if [ -f "$HOME/.zshrc" ]; then
    PROFILE="$HOME/.zshrc"
  elif [ -f "$HOME/.bashrc" ]; then
    PROFILE="$HOME/.bashrc"
  elif [ -f "$HOME/.profile" ]; then
    PROFILE="$HOME/.profile"
  fi

  if [ -n "$PROFILE" ] && ! grep -q "$INSTALL_DIR" "$PROFILE" 2>/dev/null; then
    echo "export PATH=\"$INSTALL_DIR:\$PATH\"" >> "$PROFILE"
    echo "✓ Added $INSTALL_DIR to $PROFILE"
    echo "  Restart your terminal or run: source $PROFILE"
  else
    echo "⚠  $INSTALL_DIR is not in your PATH"
    echo "   Add to your shell profile (.bashrc or .zshrc):"
    echo "   export PATH=\"\$HOME/.local/bin:\$PATH\""
  fi
fi

echo ""
echo "Run: $BIN_NAME --help"
"$INSTALL_PATH" --version 2>/dev/null || true
