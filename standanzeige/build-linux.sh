#!/usr/bin/env bash
# ============================================================================
# build-linux.sh – baut die Standanzeige-App fuer Linux (x64) mit dem
# eingebauten Stand-PC und legt sie als tar.gz mit Datum/Uhrzeit im Namen
# unter standanzeige/Versionen/ ab.
#
# Voraussetzungen (einmalig): Flutter wie fuer build-apk.sh, dazu
#   sudo apt install clang cmake ninja-build pkg-config libgtk-3-dev
#
# Auf dem Zielrechner: Archiv entpacken, ./standanzeige starten
# (--vollbild fuer Kiosk-Betrieb, F11 schaltet um). Laufzeit-Pakete:
# libgtk-3-0 (bei jedem Desktop vorhanden).
# ============================================================================
set -euo pipefail

BASE="$(cd "$(dirname "$0")" && pwd)"
OUT="$BASE/Versionen"
export PATH="$HOME/development/flutter/bin:$PATH"
command -v flutter >/dev/null || { echo "flutter nicht gefunden" >&2; exit 1; }

cd "$BASE"
flutter pub get
flutter build linux --release

BUNDLE="$BASE/build/linux/x64/release/bundle"
echo "Stand-PC fuer Linux (amd64) ..."
(cd "$BASE/../standpc" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o "$BUNDLE/standpc" .)

stamp="$(date +%Y%m%d-%H%M)"
version="$(awk '/^version:/ {print $2}' pubspec.yaml)"
name="Standanzeige_${version%%+*}_${stamp}_linux-x64"
mkdir -p "$OUT"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cp -a "$BUNDLE" "$tmp/Standanzeige"
tar -C "$tmp" -czf "$OUT/$name.tar.gz" Standanzeige
echo
echo "Linux-Version abgelegt: $OUT/$name.tar.gz"
ls -la "$OUT/$name.tar.gz"
