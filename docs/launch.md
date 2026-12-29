# Launch checklist and submission drafts

Draft for M7-T09. Nothing here has been submitted anywhere. Submission waits
until `v1.0.0` is tagged, CI has published the images and the owner has done
the walkthrough on the release.

## awesome-selfhosted submission

Target list: [awesome-selfhosted](https://github.com/awesome-selfhosted/awesome-selfhosted),
category "Note-taking & Editors" (verify the exact category at submission
time; the list's own README governs).

Submission body, per the list's template:

```
- [Thicket](https://github.com/flungster/thicket) - Self-hosted notes and
  knowledge base in plain Markdown, with wiki-style links, backlinks,
  collections, publishing and backups. No AI features.
```

Checklist before submitting:

- [ ] `v1.0.0` tagged and pushed, GitHub release exists with the CHANGELOG notes.
- [ ] GHCR images published for `v1.0.0` (api, web, export; `:1`, `:1.0`, `:1.0.0`, `:latest`).
- [ ] Screenshots added (see below).
- [ ] An account on the list exists for the submission PR (owner's choice).

## Screenshots

T09 asks for screenshots in the README. None exist yet; none were invented.
When taken, they belong in `docs/screenshots/` (or an images host) and get
linked from the README's top. Suggested set: page tree + editor, a
collection table view, a published page, the backup settings page. Both
light and dark themes.

## Other launch items (owner)

- Consider a release announcement (self-hosted communities, the app's own
  site if there is one). Not drafted here.
- The Unraid template and Portainer stack (T08) are marked untested; both
  still reference `:0.5` images. Once `:1` exists, switch their tags and
  retest before pointing anyone at them. `deploy/compose.yaml` already
  defaults to `${THICKET_VERSION:-1}`.