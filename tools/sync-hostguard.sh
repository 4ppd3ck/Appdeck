#!/usr/bin/env bash
# Syncs the canonical network guard (Appdeck/pkg/hostguard/hostguard.go) into
# standalone Go apps under Apps/ so every app stays self-contained/zippable
# without code drift.
#
# Usage:
#   ./Appdeck/tools/sync-hostguard.sh          # update all targets
#   ./Appdeck/tools/sync-hostguard.sh --check  # exit 1 if any target drifted
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
SRC="$ROOT/Appdeck/pkg/hostguard/hostguard.go"
CHECK=0
if [ "${1:-}" = "--check" ]; then
  CHECK=1
fi

# Targets: "<relative-path>|<package>|<mode>"
# mode:
#   pkg      -> package hostguard (exact copy)
#   full     -> package <pkg> + unexported hostGuard/tokenFence/fromLoopback aliases
#   hostonly -> package <pkg> + hostGuard alias (for apps with custom tokenfence.go)
TARGETS=(
  "Apps/wNet/internal/hostguard/hostguard.go|hostguard|pkg"
  "Apps/wTower/hostguard.go|wtower|full"
  "Apps/wHawk/cmd/whawk/hostguard.go|main|hostonly"
  "Apps/wGrid/cmd/wgrid/hostguard.go|main|full"
  "Apps/wGauge/cmd/spacelens/hostguard.go|main|full"
  "Apps/wPurge/cmd/wpurge/hostguard.go|main|full"
  "Apps/ClipVault/cmd/clipvault/hostguard.go|main|hostonly"
  "Apps/SecretSweep/cmd/secretsweep/hostguard.go|main|hostonly"
  "Apps/DroidScopeMonitor/hostguard.go|main|full"
  "Apps/SnapshotDeck/cmd/snapshotdeck/guard.go|main|full"
  "Apps/VaultNotes/cmd/vaultnotes/guard.go|main|full"
  "Apps/MailSift/cmd/mailsift/guard.go|main|full"
  "Apps/LossKeeper/cmd/losskeeper/guard.go|main|full"
)

render_target() {
  local pkg="$1" mode="$2"
  if [ "$mode" = "pkg" ]; then
    cat "$SRC"
    return
  fi
  python3 - "$SRC" "$pkg" "$mode" <<'PY'
import sys
src, pkg, mode = sys.argv[1], sys.argv[2], sys.argv[3]
text = open(src, "r", encoding="utf-8").read()
# Replace package declaration and add generated header.
lines = text.splitlines(True)
out = ["// Code generated from Appdeck/pkg/hostguard/hostguard.go; DO NOT EDIT.\n"]
for line in lines:
    if line.startswith("package hostguard"):
        out.append(f"package {pkg}\n")
    else:
        out.append(line)
out.append("\nfunc hostGuard(bindHost string, next http.Handler) http.Handler {\n\treturn Guard(bindHost, next)\n}\n")
out.append("\nfunc hostAllowed(hostPort, bindHost string) bool {\n\treturn HostAllowed(hostPort, bindHost)\n}\n")
out.append("\nfunc urlHost(origin string) string {\n\treturn URLHost(origin)\n}\n")
if mode == "full":
    out.append("\nfunc tokenFence(token string, next http.Handler) http.Handler {\n\treturn TokenFence(token, next)\n}\n")
    out.append("\nfunc fromLoopback(r *http.Request) bool {\n\treturn FromLoopback(r)\n}\n")
sys.stdout.write("".join(out))
PY
}

drift=0
for entry in "${TARGETS[@]}"; do
  IFS="|" read -r rel pkg mode <<< "$entry"
  dst="$ROOT/$rel"
  tmp="$(mktemp)"
  render_target "$pkg" "$mode" > "$tmp"
  if [ "$CHECK" = "1" ]; then
    if ! cmp -s "$tmp" "$dst"; then
      echo "DRIFT: $rel (run ./Appdeck/tools/sync-hostguard.sh)" >&2
      drift=1
    fi
    rm -f "$tmp"
  else
    mv "$tmp" "$dst"
    echo "synced $rel"
  fi
done

if [ "$drift" = "1" ]; then
  exit 1
fi
