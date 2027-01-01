// Fake data for the prototype. Nothing is saved; reloading resets it.
window.proto = window.proto || {};

proto.data = {
  workspace: "Home lab wiki",

  spaces: {
    homelab: { id: "homelab", name: "Homelab" },
    family: { id: "family", name: "Family" },
  },

  pages: {
    network: { id: "network", title: "Network", space: "homelab", parent: null, children: ["vlan"], type: "page" },
    vlan: { id: "vlan", title: "VLAN plan", space: "homelab", parent: "network", children: [], type: "page" },
    backup: { id: "backup", title: "Backup plan", space: "homelab", parent: null, children: [], type: "page" },
    services: { id: "services", title: "Services", space: "homelab", parent: null, children: [], type: "collection" },
    recipes: { id: "recipes", title: "Recipes", space: "family", parent: null, children: [], type: "page" },
  },

  // top-level page order per space
  spaceOrder: {
    homelab: ["network", "backup", "services"],
    family: ["recipes"],
  },

  favorites: ["backup"],
  recents: ["vlan", "services"],

  hasProperties: true,
  pageProperties: [
    { label: "Status", value: "Active" },
    { label: "Owner", value: "Felix" },
    { label: "Updated", value: "2026-12-28" },
  ],

  spaceHome: {
    name: "Homelab",
    description: "Everything about the home network and its machines.",
    recent: [
      { title: "VLAN plan", first: "Segments for cameras, IoT and the lab.", who: "Felix", when: "2 hours ago" },
      { title: "Services", first: "What runs where, and how often.", who: "Felix", when: "yesterday" },
      { title: "Backup plan", first: "What we back up and how we test.", who: "Felix", when: "3 days ago" },
    ],
  },

  // the page the #page screen shows
  currentPage: "backup",
  pageTitle: "Homelab backup plan",
  pageTags: ["backup", "ops"],

  // blocks of the page screen, in order (spec §5)
  pageBlocks: [
    { type: "h2", text: "What we back up" },
    {
      type: "text",
      html: 'Backups follow the <a data-target="link" href="https://restic.readthedocs.io">restic documentation</a>. A nightly job runs at 02:00 and keeps 14 snapshots.',
    },
    { type: "bulleted", text: "Photos" },
    { type: "bulleted", text: "Documents" },
    { type: "numbered", text: "Stop the containers" },
    { type: "todo", text: "Test a restore" },
    { type: "quote", text: "A backup you have not restored is a hope." },
    { type: "callout", text: "The NAS is not a backup." },
    { type: "toggle", text: "Old setup", inner: "Restic to two USB disks, by hand." },
    {
      type: "code",
      language: "bash",
      lines: ["#!/bin/sh", "restic -r /srv/backups backup /home", "restic forget --keep-daily 14 --prune"],
    },
    { type: "divider" },
    { type: "table" },
    { type: "image" },
  ],

  // the Services collection (spec §6)
  collection: {
    title: "Services",
    views: [
      { id: "all", label: "All" },
      { id: "open", label: "Open" },
    ],
    rows: [
      { id: "r1", name: "Jellyfin", status: "Doing", host: "NUC", updated: "2026-12-28" },
      { id: "r2", name: "Pi-hole", status: "Todo", host: "Raspberry Pi", updated: "2026-12-27" },
      { id: "r3", name: "Vaultwarden", status: "Done", host: "NUC", updated: "2026-12-20" },
    ],
  },

  // search results and tags (spec §10)
  searchResults: [
    { title: "Network", space: "homelab", tags: ["network"], days: 2, snippet: "Diagram, addresses and the switch layout." },
    { title: "VLAN plan", space: "homelab", tags: ["network"], days: 0, snippet: "Segments for cameras, IoT and the lab." },
    { title: "Services", space: "homelab", tags: ["ops", "backup"], days: 5, snippet: "What runs where, and how often." },
    { title: "Recipes", space: "family", tags: [], days: 40, snippet: "Weeknight dinners the family repeats." },
  ],
  tags: [
    { name: "backup", count: 1 },
    { name: "ops", count: 1 },
    { name: "network", count: 2 },
  ],

  // breadcrumbs per screen
  crumbs: {
    page: ["Homelab", "Backup plan"],
    collection: ["Services"],
    space: ["Homelab"],
    search: ["Search"],
    tags: ["Tags"],
  },
};

proto.isMac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

// ⌘ on Mac, Ctrl elsewhere (spec §2)
proto.modKey = () => (proto.isMac ? "⌘" : "Ctrl");