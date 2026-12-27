#!/bin/bash
# Run against the exact committed tree, never a checkout containing operator data.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
base=${1:-origin/main}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git merge-base --is-ancestor "$base" HEAD
git archive HEAD | tar -x -C "$tmp"
if git ls-tree -r --name-only HEAD | grep -Eiv '^(web/(package(-lock)?|tsconfig)\.json)$' | grep -Ei '(^|/)(key|\.env[^/]*|data|exchange|backups|private)(/|$)|\.(key|env|pem|db.*|sqlite.*|m3u.*|xml.*|gz|zip|log|har|bak|patch|csv|json)$' >/dev/null; then
  echo 'Blocked: unexpected private or export file type' >&2
  exit 1
fi
if git log --format='%ae%n%ce%n%B' "$base..HEAD" | grep -Ei '@' | grep -Eiv '^[^ @]+@(users.noreply.github.com|noreply.github.com)$|^noreply@perplexity\.ai$|^Co-authored-by: Perplexity <noreply@perplexity\.ai>$' >/dev/null; then
  echo 'Review outgoing commit metadata for personal addresses' >&2
  exit 1
fi
if grep -rIEq '(STUDIO_ZIP|CHANMESH_ADMIN_PASSWORD)=[[:alnum:]]|https?://[^ /]+:[^ /]+@' "$tmp"; then
  echo 'Review literal deployment settings' >&2
  exit 1
fi
gitleaks dir --no-banner --redact=100 "$tmp"
gitleaks git --no-banner --redact=100 --log-opts="$base..HEAD" .
