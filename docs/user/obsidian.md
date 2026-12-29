# Migrating from Obsidian

Thicket imports an Obsidian vault (or any folder of Markdown files) as a ZIP
archive. Folders become pages, `[[wiki links]]` are resolved by file name,
`![[image.png]]` embeds become attachment images, and front matter is kept as
it is. The `.obsidian/` settings folder is ignored.

## Before you start

- Zip the vault folder (the folder that contains `.obsidian/`, or the folder
  of Markdown files). One ZIP, up to 500 MB by default
  (`THICKET_MAX_IMPORT_MB`), at most 50,000 entries and 2 GB uncompressed.
- Decide where it should land: a space, or a page inside a space.

## Import

1. In the sidebar, open the space (or right-click the page with its menu)
   and choose **Import**.
2. In the dialog, set **Source** to **Obsidian vault** and pick your ZIP.
3. Start the import. It runs as a background job; the dialog shows progress
   and, when done, a report: pages created, links resolved and unresolved,
   and warnings.

Everything lands under one new page titled
"Imported from Obsidian <date>", so trashing that one page undoes the whole
import. Pages get the import time as their timestamps.

## What happens to what

| In the vault                       | In Thicket                                                             |
| ---------------------------------- | ---------------------------------------------------------------------- |
| A folder                           | A page; a folder with a same-named `.md` sibling merges into that page |
| `Note.md`                          | A page titled "Note"                                                   |
| `[[Note]]`, `[[Note\|shown text]]` | A page link, resolved by file name after import                        |
| `![[image.png]]`                   | An attachment image on the page                                        |
| YAML front matter                  | Kept as-is (Thicket reads `title` and a few of its own keys)           |
| `.obsidian/`, other dot-folders    | Ignored                                                                |
| Broken links                       | Listed as unresolved in the report; the text stays                     |

## After the import

- An import **always creates new pages** — it never updates or merges with
  existing ones, even if you import the same ZIP twice. Import once.
- Check the report for unresolved links: they usually mean a file name was
  duplicated or a link pointed outside the vault.
- Obsidian-style tags in front matter survive as front matter; Thicket has
  its own tag system you can adopt afterwards.
- The export direction also works: Thicket exports can be read by Obsidian
  (wiki links, attachments in `_attachments/`), so a round trip is possible.

## Thicket-to-Thicket and plain Markdown

The same dialog takes a **Thicket** ZIP (an exact export, restoring titles,
order and links) or a **Markdown** ZIP with the same rules as the Obsidian
source, minus wikilink-specific handling. CSV files go into collections
instead — see the collections documentation.
