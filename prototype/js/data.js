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

  // the page the #page screen shows
  currentPage: "backup",
  pageTitle: "Homelab backup plan",
  pageTags: ["backup", "ops"],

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