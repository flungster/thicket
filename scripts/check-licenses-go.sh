#!/bin/sh
# check-licenses-go.sh — every Go dependency of apps/api must carry a licence
# from the ADR-0012 allow-list (engineering-standards.md §4.1).
set -eu

cd "$(dirname "$0")/../apps/api"

ALLOW="MIT Apache-2.0 BSD-2-Clause BSD-3-Clause ISC MPL-2.0 Zlib 0BSD Unlicense PostgreSQL CC0-1.0 OFL-1.1"

# Own modules carry no third-party licence requirement.
csv="$(GOWORK=off go run github.com/google/go-licenses/v2@v2.0.1 csv ./... 2>/dev/null \
  | grep -v '^github.com/flungster/thicket' || true)"

rc=0
for lic in $(printf '%s\n' "$csv" | cut -d, -f3 | sort -u); do
  [ -n "$lic" ] || continue
  ok=0
  for a in $ALLOW; do
    [ "$lic" = "$a" ] && ok=1
  done
  if [ "$ok" -eq 0 ]; then
    echo "disallowed Go licence: $lic" >&2
    printf '%s\n' "$csv" | grep ",$lic\$" >&2 || true
    rc=1
  fi
done

if [ "$rc" -eq 0 ]; then
  echo "check-licenses-go: OK"
fi
exit "$rc"