# Spec — Markdown dialect, front-matter, attachments, export layout

_Status: v1.0 · 2026-12-20_

## 1. Base dialect

**CommonMark + GitHub Flavored Markdown** (tables, task lists, strikethrough, autolinks), plus the extensions in §3. Parsers: remark (web, via Milkdown) and goldmark with the GFM and meta extensions (Go). The shared corpus in `testdata/markdown/` defines expected behavior for both.

Raw HTML is **not** part of the dialect, with one exception: `<details>`/`<summary>` (§3.4). Any other HTML in content is kept in the stored Markdown but rendered as escaped text.

## 2. Page file format {#file}

A page as a file (export, raw view, raw edit):

```
---
<frontmatterRaw>
---
<contentMd>
```

- If `frontmatterRaw` is empty, the file is just `contentMd` (no fences).
- **Splitting** a file on import or raw edit: if the first line is exactly `---`, the front-matter runs until the next line that is exactly `---` (or `...`). Everything between the fences is `frontmatterRaw` (byte-exact, including comments and trailing newline). The rest after the closing fence's newline is `contentMd`. Otherwise `frontmatterRaw = ""`.
- Front-matter must parse as a YAML **mapping** (or be empty). Anything else is a validation error.
- `properties` = the parsed mapping converted to JSON. YAML dates stay ISO strings. Non-JSON-representable values (anchors, custom tags) are a validation error.
- The page **title is not in the front-matter**. It is its own field (`pages.title`) and becomes the file name on export.

### 2.1 Reserved front-matter keys

| Key | Meaning |
|---|---|
| `tags` | List of tag names (or a single string). Drives `page_tags`. Obsidian-compatible. |
| `thicket` | **Export/import only.** Written by the exporter, stripped by the importer, and never stored in `frontmatterRaw`. Contains `id`, `icon`, `createdAt`, `updatedAt`, and for collection pages `collection: { schema, views }` (§6). |

All other top-level keys are user properties. For collection rows they are the property values (`specs/collections.md`).

### 2.2 Editing properties without losing formatting
`PATCH /pages/{id}/properties` uses the `go.yaml.in/yaml/v4` node API: parse `frontmatterRaw` into a node tree, replace/add/remove only the affected top-level key nodes, and re-encode. Keys that weren't touched keep their order and comments. If re-encoding would change untouched lines (detected by comparing them), fall back to appending/removing whole `key: value` lines textually. Both paths are covered by tests in the corpus (`testdata/markdown/frontmatter/`).

## 3. Thicket extensions

### 3.1 Page links
```
[[Page title|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]]
[[Page title]]
```
- **Resolved form:** `[[<display title>|<page uuid>]]`. The UUID is the target. The title is what readers see.
- **Unresolved form:** `[[<title>]]`. Resolution looks for a live page with that exact title (case-insensitive) in the same space, then any space the author can read. On match, the link is recorded as resolved in `page_links`, but the stored text is **not** rewritten (rewriting happens only in the editor when the user picks a suggestion).
- **Disambiguation rule (Obsidian compatibility):** if the part after `|` is a UUID, it is a Thicket target. Otherwise the syntax is Obsidian's `[[target|alias]]`: target = the part before `|`, display = the part after.
- Titles may not contain `[`, `]` or `|` inside a page link; the editor escapes them by substituting the Unicode lookalikes `［`, `］`, `｜` in the display text only.
- **Rename propagation:** after a title change, a `RENAME_LINKS` job rewrites the display text of resolved links (`[[Old|id]]` → `[[New|id]]`) in linking pages. It updates `content_md` directly without bumping `version` or creating revisions, unless the page is being edited (presence active), in which case it skips the page and retries in 10 minutes (max 6 tries). (M4) A linking page is rewritten only if the user who last updated it is active and can read the renamed page; otherwise it keeps the old title.

### 3.2 Embeds
```
![[Page title|<uuid>]]
```
Embeds a page's rendered content (read-only, one level deep, no recursion). Recorded as `EMBED` links.

Server-side rendering limits (Q-028): each target is fetched and rendered once per request and the result reused. A page expands at most 100 embeds and 5 MiB of embedded output; an embed past either limit renders as the unavailable placeholder.

### 3.3 Callouts (GitHub alert syntax)
```
> [!NOTE]
> Text
```
Types: `NOTE`, `TIP`, `IMPORTANT`, `WARNING`, `CAUTION`. An optional title may follow the marker on the same line (`> [!TIP] Shortcut`). Unknown types render as `NOTE`.

### 3.4 Toggles
```
<details>
<summary>Title</summary>

Body Markdown (blank line after summary is required)

</details>
```

### 3.5 Collection view embed
````
```thicket-view
collection: <collection page uuid>
view: <view uuid>
```
````
A fenced block, so other renderers show it as code instead of breaking. The editor renders it as a live view. Recorded as an `EMBED` link to the collection page. Behavior and permissions: `specs/collections.md` §9. Published pages show the unavailable-embed placeholder instead.

### 3.6 Reserved for later (render as code blocks in v1.0)
Fenced `mermaid` and `math` blocks.

## 4. Attachments {#attachments}

- Referenced as standard Markdown: images `![alt](/api/v1/files/<fileId>/<filename>)`, other files `[filename](/api/v1/files/<fileId>/<filename>)`.
- Blob storage: `<data>/files/sha256/<hh>/<hh>/<full-hex>` where `hh` are the first two byte pairs of the hex digest. Identical uploads share one blob but get separate `attachments` rows.
- Filenames are sanitized: strip path separators and control characters, collapse whitespace, max 255 bytes, keep the extension.

## 5. Rendering (server-side: share pages, HTML export, embeds)

goldmark (GFM + Thicket extensions) → HTML → **bluemonday** UGC policy extended with: `details`, `summary`, `mark`, the callout `div` classes, `input[type=checkbox][disabled]` for task lists, and the `class` attributes Chroma emits. Code highlighting uses **Chroma** with CSS classes (no inline styles). Links to `/api/v1/files/...` are rewritten to the share or export path. Page links render as `<a class="wikilink">`; unresolved ones as `<span class="wikilink-missing">`.

## 6. Export layout (Markdown ZIP)

```
<export-name>/
├── <Space name>/
│   ├── <Page title>.md
│   ├── <Page title>/                 # folder only if the page has children
│   │   ├── <Child title>.md
│   │   └── …
│   └── …
└── _attachments/
    └── <fileId>-<filename>
```
- File and folder names: the title with `/ \ : * ? " < > |` and control characters replaced by `-`, trimmed, max 120 bytes. Empty titles become `Untitled`. Name clashes among siblings get ` (2)`, ` (3)`.
- Each file gets a `thicket:` front-matter key (§2.1), merged after the user's front-matter text, so user text stays byte-identical above it.
- Page links are kept as-is **and** an export option (`linkStyle`: `WIKI` (default) or `RELATIVE`) can convert resolved links to standard relative links `[Title](../Other/Title.md)`, for tools that don't read page links. Obsidian reads `WIKI` exports directly.
- Attachment URLs are rewritten to relative paths into `_attachments/`.
- Collections: the collection page's `.md` carries `thicket.collection.schema` and `thicket.collection.views`. Each view includes its `id`, so an importer can remap `thicket-view` blocks. Rows are its child pages, with property values as normal front-matter keys.

## 7. Import mapping

| Source | Rules |
|---|---|
| Thicket ZIP | Exact reverse of §6. `thicket.id` is used to rebuild links; new UUIDs are assigned, and a map old→new rewrites `[[…\|uuid]]`. Round-trip test: export → import → export gives identical files except IDs and timestamps. |
| Markdown folder / Obsidian vault | Folders → pages (a folder with a same-named `.md` sibling merges into that page; otherwise an empty page titled after the folder). `[[target\|alias]]` and `[[target]]` are resolved by file name after import. `![[image.png]]` → attachment image. Front-matter kept as-is. `.obsidian/` ignored. |
| Notion export ZIP (Markdown & CSV) | Strip the trailing ` <32-hex-id>` from file and folder names. Rewrite relative links between exported files to page links. Each database CSV with its folder of row pages → a collection, with types inferred from values (§ in `specs/collections.md#csv`). Notion callouts exported as HTML `<aside>` → Thicket callouts. |
| CSV | Into an existing collection (header row → properties by name; unknown columns create properties with inferred types). Matching, preview and update rules: `specs/collections.md#csv`. |
