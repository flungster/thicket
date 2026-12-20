#!/bin/sh
# check-licenses-web.sh — every production web dependency must carry a licence
# from the ADR-0012 allow-list (engineering-standards.md §4.1).
set -eu

cd "$(dirname "$0")/../apps/web"

# `pnpm licenses list` groups dependencies by SPDX licence id; check the keys.
pnpm licenses list --prod --json 2>/dev/null | ALLOW="MIT Apache-2.0 BSD-2-Clause BSD-3-Clause ISC MPL-2.0 Zlib 0BSD Unlicense PostgreSQL CC0-1.0" node -e '
let s = ""
process.stdin.on("data", (d) => (s += d))
process.stdin.on("end", () => {
  const allow = new Set((process.env.ALLOW || "").split(" ").filter(Boolean))
  const licences = Object.keys(JSON.parse(s))
  const bad = licences.filter((l) => !allow.has(l))
  if (bad.length > 0) {
    console.error("disallowed web licences: " + bad.join(", "))
    process.exit(1)
  }
  console.log("check-licenses-web: OK (" + licences.length + " licences)")
})
'