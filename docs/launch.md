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
  collections, publishing and backups. No built-in AI features.
```

Checklist before submitting:

- [ ] `v1.0.0` tagged and pushed, GitHub release exists with the CHANGELOG notes.
- [ ] GHCR images published for `v1.0.0` (api, web, export; `:1`, `:1.0`, `:1.0.0`, `:latest`).
- [x] Screenshots added (see below).
- [ ] An account on the list exists for the submission PR (owner's choice).

## Screenshots

The README shows the editor and a collection, from `docs/screenshots/`, with
invented content, in the dark theme. Still worth adding: a published page, the
backup settings page and light-theme shots.

## Other launch items (owner)

- Consider a release announcement (self-hosted communities, the app's own
  site if there is one). Not drafted here.
- `deploy/compose.yaml`, the Portainer stack and the Unraid template point at
  `:1`. The Unraid and Portainer files (T08) are marked untested: retest all
  three against the `v1.0.0` images before pointing anyone at them.
