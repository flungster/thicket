// One action registry (spec §2). Every menu, toolbar and the palette is a list of ids.
window.proto = window.proto || {};

const DEFS = {
  open: { icon: "external", edits: false },
  "open-new-tab": { icon: "external", edits: false },
  "copy-link": { icon: "link", edits: false },
  "add-subpage": { icon: "plus", edits: true },
  rename: { icon: "type", edits: true },
  duplicate: { icon: "copy", edits: true },
  move: { label: "Move to", icon: "folder", edits: true },
  favorite: {
    icon: "star",
    edits: false,
    label: (t) => (proto.data.favorites.includes(pageId(t)) ? "Remove from favorites" : "Add to favorites"),
  },
  convert: {
    icon: "table",
    edits: true,
    label: (t) => (isCollection(t) ? "Turn back into page" : "Turn into collection"),
  },
  export: { icon: "export", edits: false },
  import: { icon: "import", edits: true },
  delete: { icon: "trash", edits: true, danger: true },
  history: { icon: "history", shortcut: "⌘⇧H", edits: false },
  "new-page": { icon: "plus", edits: true },
  "new-collection": { icon: "table", edits: true },
  settings: { icon: "settings", edits: true },
};

// Menu contents in order; "-" is a separator (spec §4.1).
const MENUS = {
  "sidebar-page": [
    "open-new-tab", "copy-link", "-",
    "add-subpage", "rename", "duplicate", "move", "favorite", "convert", "-",
    "export", "import", "-",
    "delete",
  ],
  "page-top": [
    "open-new-tab", "copy-link", "-",
    "add-subpage", "rename", "duplicate", "move", "history", "favorite", "convert", "-",
    "export", "import", "-",
    "delete",
  ],
  space: ["new-page", "new-collection", "-", "export", "import", "-", "settings"],
  favorite: ["open-new-tab", "copy-link", "-", "favorite"],
  recent: ["open-new-tab", "copy-link", "-", "favorite"],
};

const TARGET_CONTENT = {
  "sidebar-page": "sidebar-page",
  space: "space",
  favorite: "favorite",
  recent: "recent",
};

const SHORTCUTS = {
  history: "⌘⇧H",
};

function pageId(t) {
  return t && t.dataset ? t.dataset.id : null;
}
function isCollection(t) {
  const p = proto.data.pages[pageId(t)];
  return !!p && p.type === "collection";
}
function capitalize(s) {
  return s.charAt(0).toUpperCase() + s.slice(1);
}

proto.newId = function (base) {
  let n = 2;
  while (proto.data.pages[`${base}-${n}`]) n++;
  return `${base}-${n}`;
};

proto.actions = {
  defs: DEFS,
  menus: MENUS,
  handlers: {},

  contentForTarget(kind) {
    return TARGET_CONTENT[kind] || null;
  },

  label(id, target) {
    const def = DEFS[id] || {};
    if (typeof def.label === "function") return def.label(target);
    if (def.label) return def.label;
    return id
      .split("-")
      .map(capitalize)
      .join(" ");
  },

  formatShortcut(s) {
    if (proto.isMac) return s;
    return s.replace("⌘", "Ctrl+").replace("⌥", "Alt+").replace("⇧", "Shift+");
  },

  readOnly() {
    return document.documentElement.classList.contains("readonly");
  },

  // ids that remain for this menu and target; unavailable actions are left out
  availableIds(contentKey, target) {
    const ids = [];
    for (const id of MENUS[contentKey] || []) {
      if (id === "-") {
        if (ids.length && ids[ids.length - 1] !== "-") ids.push("-");
        continue;
      }
      const def = DEFS[id] || {};
      if (this.readOnly() && def.edits) continue;
      if (def.available && !def.available(target)) continue;
      ids.push(id);
    }
    while (ids[ids.length - 1] === "-") ids.pop();
    return ids;
  },

  run(id, target) {
    const byKind = this.handlers[id];
    const fn = byKind && (byKind[target && target.dataset ? target.dataset.target : ""] || byKind["*"]);
    if (fn) {
      fn(target);
    } else {
      proto.toast.show(`${this.label(id, target)}: not in the prototype`);
    }
  },
};

// Register a handler for one action id, for target kinds ("*" = any).
proto.onAction = function (id, kind, fn) {
  proto.actions.handlers[id] = proto.actions.handlers[id] || {};
  proto.actions.handlers[id][kind] = fn;
};