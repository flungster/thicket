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
  "turn-into": { icon: "type", edits: true, submenu: "turn-into" },
  "move-up": { icon: "arrowUp", edits: true },
  "move-down": { icon: "arrowDown", edits: true },
  "to-text": { label: "Text", icon: "type", shortcut: "⌘⌥0", edits: true },
  "to-h1": { label: "Heading 1", icon: "type", shortcut: "⌘⌥1", edits: true },
  "to-h2": { label: "Heading 2", icon: "type", shortcut: "⌘⌥2", edits: true },
  "to-h3": { label: "Heading 3", icon: "type", shortcut: "⌘⌥3", edits: true },
  "to-bulleted": { label: "Bulleted list", icon: "type", shortcut: "⌘⌥8", edits: true },
  "to-numbered": { label: "Numbered list", icon: "type", shortcut: "⌘⌥7", edits: true },
  "to-todo": { label: "To-do list", icon: "type", edits: true },
  "to-quote": { label: "Quote", icon: "type", shortcut: "⌘⇧B", edits: true },
  "to-callout": { label: "Callout", icon: "type", edits: true },
  "to-toggle": { label: "Toggle", icon: "type", edits: true },
  "to-code": { label: "Code block", icon: "type", shortcut: "⌘⌥C", edits: true },
  bold: { icon: "type", shortcut: "⌘B", edits: true },
  italic: { icon: "type", shortcut: "⌘I", edits: true },
  strike: { icon: "type", shortcut: "⌘⌥X", edits: true },
  code: { icon: "type", shortcut: "⌘E", edits: true },
  link: { label: "Add link", icon: "link", shortcut: "⌘K", edits: true },
  "open-link": { icon: "external", edits: false },
  "edit-link": { icon: "link", edits: true },
  "remove-link": { icon: "trash", edits: true, danger: true },
  "open-image": { icon: "image", edits: false },
  "download-image": { icon: "download", edits: false },
  "remove-image": { icon: "trash", edits: true, danger: true },
  "insert-row-above": { icon: "plus", edits: true },
  "insert-row-below": { icon: "plus", edits: true },
  "move-row-up": { icon: "arrowUp", edits: true },
  "move-row-down": { icon: "arrowDown", edits: true },
  "delete-row": { icon: "trash", edits: true, danger: true },
  "insert-col-left": { icon: "plus", edits: true },
  "insert-col-right": { icon: "plus", edits: true },
  "move-col-left": { icon: "arrowUp", edits: true },
  "move-col-right": { icon: "arrowDown", edits: true },
  "align-left": { icon: "type", edits: true },
  "align-center": { icon: "type", edits: true },
  "align-right": { icon: "type", edits: true },
  "delete-col": { icon: "trash", edits: true, danger: true },
  "new-page": { icon: "plus", edits: true },
  "new-collection": { icon: "table", edits: true },
  settings: { icon: "settings", edits: true },
  search: { icon: "search", edits: false },
  publish: { icon: "export", edits: true },
  profile: { icon: "user", edits: false },
  theme: { icon: "moon", edits: false, control: "theme" },
  readonly: { icon: "lock", edits: false, control: "readonly" },
  "sign-out": { icon: "external", edits: false },
  "add-property": {
    icon: "plus",
    edits: true,
    available: () => !proto.data.hasProperties,
  },
  merge: { icon: "copy", edits: true },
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
    "add-subpage", "rename", "duplicate", "add-property", "move", "history", "favorite", "convert", "-",
    "export", "import", "-",
    "delete",
  ],
  user: ["profile", "theme", "readonly", "sign-out"],
  space: ["new-page", "new-collection", "-", "export", "import", "-", "settings"],
  link: ["open-link", "edit-link", "copy-link", "remove-link"],
  image: ["open-image", "download-image", "copy-link", "-", "remove-image"],
  "table-row": ["insert-row-above", "insert-row-below", "move-row-up", "move-row-down", "-", "delete-row"],
  "table-col": [
    "insert-col-left", "insert-col-right", "move-col-left", "move-col-right", "-",
    "align-left", "align-center", "align-right", "-",
    "delete-col",
  ],
  row: ["open", "open-new-tab", "copy-link", "-", "duplicate", "delete"],
  "view-tab": ["rename", "duplicate", "-", "delete"],
  tag: ["rename", "merge", "delete"],
  block: ["turn-into", "-", "duplicate", "move-up", "move-down", "-", "delete"],
  "turn-into": [
    "to-text", "to-h1", "to-h2", "to-h3",
    "to-bulleted", "to-numbered", "to-todo",
    "to-quote", "to-callout", "to-toggle", "to-code",
  ],
  favorite: ["open-new-tab", "copy-link", "-", "favorite"],
  recent: ["open-new-tab", "copy-link", "-", "favorite"],
};

const TARGET_CONTENT = {
  "sidebar-page": "sidebar-page",
  space: "space",
  favorite: "favorite",
  recent: "recent",
  block: "block",
  link: "link",
  image: "image",
  "table-row": "table-row",
  "table-col": "table-col",
  row: "row",
  "view-tab": "view-tab",
  tag: "tag",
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