#!/usr/bin/env bash
# test-export-sidecar.sh — the export sidecar's CI test (plan M6-T03 done
# when): builds the image, runs it, and converts a fixture page — the
# converted form the api sends (callout and toggle text, a page link, an
# embedded image) — to PDF. The PDF must keep every piece of text and carry
# the image. Needs docker, curl and poppler-utils (pdftotext/pdfimages).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
IMAGE="thicket-export:test-$$"
CONTAINER="thicket-e2e-export-$$"
WORK="$(mktemp -d)"

cleanup() {
	docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
	docker image rm -f "$IMAGE" >/dev/null 2>&1 || true
	rm -rf "$WORK" >/dev/null 2>&1 || true
}
trap cleanup EXIT

command -v pdftotext >/dev/null || { echo "pdftotext missing (install poppler-utils)" >&2; exit 1; }

docker build -q -t "$IMAGE" -f "$REPO_ROOT/apps/export/Dockerfile" "$REPO_ROOT" >/dev/null
docker run -d --name "$CONTAINER" -p 127.0.0.1:0:8090 "$IMAGE" >/dev/null

PORT=""
for _ in $(seq 1 30); do
	PORT=$(docker port "$CONTAINER" 8090/tcp 2>/dev/null | head -1 | awk -F: '{print $NF}')
	[ -n "$PORT" ] && break
	sleep 1
done
[ -n "$PORT" ] || { echo "could not determine the mapped port" >&2; exit 1; }

BASE="http://127.0.0.1:${PORT}"
for _ in $(seq 1 30); do
	[ "$(curl -fsS "${BASE}/healthz" 2>/dev/null)" = "ok" ] && break
	sleep 1
done
curl -fsS "${BASE}/healthz" >/dev/null || { echo "sidecar never became healthy" >&2; exit 1; }

# The fixture is what the api POSTs after toPandocMarkdown: callouts and
# toggles as plain Markdown, page links as text, the image by file name.
cat >"$WORK/document.md" <<'EOF'
# Getting Started

See Setup Guide for the rest of the story.

> **Disk full**
> Rotate the drives before they fill up.

**Secret recipe**

Pancakes, and no secrets in the batter.

![Diagram](diagram.png)
EOF
# A minimal valid 1x1 PNG.
printf 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==' \
	| base64 -d >"$WORK/diagram.png"

curl -fsS -o "$WORK/out.pdf" \
	-F "markdown=@${WORK}/document.md" \
	-F "asset=@${WORK}/diagram.png" \
	"${BASE}/convert?to=pdf" || {
	echo "conversion failed" >&2
	docker logs "$CONTAINER" >&2 || true
	exit 1
}

[ "$(head -c 5 "$WORK/out.pdf")" = "%PDF-" ] || { echo "not a PDF" >&2; exit 1; }

TEXT="$(pdftotext "$WORK/out.pdf" -)"
for want in "Getting Started" "Setup Guide" "Disk full" "Rotate the drives" "Secret recipe" "Pancakes"; do
	grep -q "$want" <<<"$TEXT" || { echo "PDF lost the text: $want" >&2; exit 1; }
done

pdfimages -list "$WORK/out.pdf" | tail -n +3 | grep -q . || { echo "PDF has no image" >&2; exit 1; }

# Round two (R7-F03): the document references a local path, a remote URL and an
# absolute-path reference image, plus a raw Typst block. The PDF must build, keep
# the alt texts, show the Typst content as text and embed only the one staged image.
cat >"$WORK/attack.md" <<'EOF'
# Unsafe references

![local file](/etc/passwd)

![remote image](http://127.0.0.1:9/x.png)

![hidden file][ref-img]

[ref-img]: /etc/passwd

```{=typst}
TYPST-RAW-MARKER must stay text.
```

![ok](ok.png)
EOF
printf 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==' \
	| base64 -d >"$WORK/ok.png"

curl -fsS -o "$WORK/out2.pdf" \
	-F "markdown=@${WORK}/attack.md;filename=document.md" \
	-F "asset=@${WORK}/ok.png" \
	"${BASE}/convert?to=pdf" || {
	echo "unsafe-document conversion failed" >&2
	docker logs "$CONTAINER" >&2 || true
	exit 1
}

[ "$(head -c 5 "$WORK/out2.pdf")" = "%PDF-" ] || { echo "unsafe document did not yield a PDF" >&2; exit 1; }

TEXT="$(pdftotext "$WORK/out2.pdf" -)"
for want in "local file" "remote image" "hidden file" "TYPST-RAW-MARKER"; do
	grep -q "$want" <<<"$TEXT" || { echo "PDF lost the text: $want" >&2; exit 1; }
done

# Count only real images; an alpha channel shows up as a separate "smask" row.
IMAGES="$(pdfimages -list "$WORK/out2.pdf" | tail -n +3)"
COUNT="$(awk '$3 == "image"' <<<"$IMAGES" | grep -c .)" || true
if [ "$COUNT" != "1" ]; then
	echo "PDF holds $COUNT images, want only the one staged (got: $(echo "$IMAGES"))" >&2
	exit 1
fi

echo "sidecar conversion ok (restricted)"