// Sidebar frame: workspace, search, favorites, recents, spaces, trash, settings (spec §3).
window.proto = window.proto || {};

proto.sidebar = {
  row(kind, id, label, level) {
    const el = document.createElement("div");
    el.className = "row" + (level ? " lvl" + level : "");
    el.dataset.target = kind;
    if (id) el.dataset.id = id;
    const icon = document.createElement("span");
    icon.className = "row-icon";
    if (kind === "space") icon.innerHTML = proto.icon("folder");
    else if (kind === "sidebar-page" && proto.data.pages[id] && proto.data.pages[id].type === "collection")
      icon.innerHTML = proto.icon("table");
    else icon.innerHTML = proto.icon("page");
    el.appendChild(icon);
    const span = document.createElement("span");
    span.className = "row-label";
    span.textContent = label;
    el.appendChild(span);
    if (kind !== "space-static") {
      el.appendChild(proto.moreButton(kind, label));
    }
    return el;
  },

  staticRow(label, icon) {
    const el = document.createElement("div");
    el.className = "row";
    el.innerHTML =
      `<span class="row-icon">${proto.icon(icon)}</span><span class="row-label">${proto.esc(label)}</span>`;
    return el;
  },

  section(title) {
    const el = document.createElement("div");
    el.className = "side-section";
    el.textContent = title;
    return el;
  },

  render() {
    const d = proto.data;
    const side = document.getElementById("sidebar");
    side.textContent = "";

    const ws = document.createElement("div");
    ws.className = "ws";
    ws.textContent = d.workspace;
    side.appendChild(ws);

    const searchRow = document.createElement("button");
    searchRow.className = "row search-row";
    searchRow.innerHTML =
      `<span class="row-icon">${proto.icon("search")}</span><span class="row-label">Search</span>` +
      `<span class="kbd">${proto.isMac ? "⌘K" : "Ctrl K"}</span>`;
    searchRow.addEventListener("click", () => proto.palette.open());
    side.appendChild(searchRow);

    side.appendChild(this.section("Favorites"));
    for (const id of d.favorites) side.appendChild(this.row("favorite", id, d.pages[id].title));
    side.appendChild(this.section("Recent"));
    for (const id of d.recents) side.appendChild(this.row("recent", id, d.pages[id].title));

    side.appendChild(this.section("Spaces"));
    for (const spaceId of Object.keys(d.spaces)) {
      side.appendChild(this.row("space", spaceId, d.spaces[spaceId].name));
      this.renderPages(side, d.spaceOrder[spaceId], 1);
    }

    side.appendChild(this.staticRow("Trash", "trash"));
    side.appendChild(this.staticRow("Settings", "settings"));

    const foot = document.createElement("div");
    foot.className = "side-foot";
    const userRow = document.createElement("div");
    userRow.className = "row";
    userRow.innerHTML = `<span class="row-icon">${proto.icon("user")}</span><span class="row-label">Felix</span>`;
    userRow.appendChild(proto.moreButton("user", "Account"));
    foot.appendChild(userRow);
    side.appendChild(foot);
  },

  renderPages(parent, ids, level) {
    for (const id of ids) {
      const page = proto.data.pages[id];
      parent.appendChild(this.row("sidebar-page", id, page.title, level));
      this.renderPages(parent, page.children, level + 1);
    }
  },
};

proto.frame = {
  toggleTheme() {
    document.documentElement.classList.toggle("dark");
  },

  toggleReadonly() {
    document.documentElement.classList.toggle("readonly");
    proto.menu.refreshMoreButtons();
  },

  init() {
    proto.sidebar.render();

    document.querySelector('[data-more="page-top"]').innerHTML = proto.icon("more");
    const sideToggle = document.querySelector('[data-control="sidebar"]');
    sideToggle.innerHTML = proto.icon("menu");
    const narrow = window.matchMedia("(max-width: 767px)");
    sideToggle.addEventListener("click", () => {
      const cls = narrow.matches ? "sidebar-open" : "sidebar-closed";
      document.documentElement.classList.toggle(cls);
    });
    narrow.addEventListener("change", () => {
      document.documentElement.classList.remove("sidebar-open", "sidebar-closed");
    });

    // prototype control: switch the page between having properties and not
    const moreTop = document.querySelector('[data-more="page-top"]');
    const hp = document.createElement("button");
    hp.className = "ctl";
    hp.dataset.control = "has-properties";
    hp.setAttribute("aria-label", "Properties");
    hp.setAttribute("aria-pressed", String(proto.data.hasProperties));
    hp.innerHTML = proto.icon("page");
    hp.addEventListener("click", () => {
      proto.data.hasProperties = !proto.data.hasProperties;
      hp.setAttribute("aria-pressed", String(proto.data.hasProperties));
      const panel = document.querySelector('[data-region="properties"]');
      if (panel) panel.hidden = !proto.data.hasProperties;
    });
    moreTop.before(hp);

    proto.onAction("theme", "*", () => this.toggleTheme());
    proto.onAction("readonly", "*", () => this.toggleReadonly());

    proto.router.init();
  },
};

// ---- sidebar actions that really work (spec §7) ----

function pageRow(id) {
  return document.querySelector(`[data-target="sidebar-page"][data-id="${id}"]`);
}

proto.onAction("rename", "sidebar-page", (row) => {
  const id = row.dataset.id;
  proto.inlineEdit(row, proto.data.pages[id].title, (value) => {
    if (value) proto.data.pages[id].title = value;
    proto.sidebar.render();
  });
});

proto.onAction("duplicate", "sidebar-page", (row) => {
  const id = row.dataset.id;
  const src = proto.data.pages[id];
  const newId = proto.newId(id);
  const copy = JSON.parse(JSON.stringify(src));
  copy.id = newId;
  copy.title = `${src.title} (copy)`;
  copy.children = [];
  proto.data.pages[newId] = copy;
  if (src.parent) {
    const sibs = proto.data.pages[src.parent].children;
    sibs.splice(sibs.indexOf(id) + 1, 0, newId);
  } else {
    const order = proto.data.spaceOrder[src.space];
    order.splice(order.indexOf(id) + 1, 0, newId);
  }
  proto.sidebar.render();
});

proto.onAction("favorite", "*", (row) => {
  const id = row.dataset.id;
  const favs = proto.data.favorites;
  const i = favs.indexOf(id);
  if (i >= 0) favs.splice(i, 1);
  else favs.push(id);
  proto.sidebar.render();
});

proto.onAction("delete", "sidebar-page", (row) => {
  const id = row.dataset.id;
  const snapPages = JSON.parse(JSON.stringify(proto.data.pages));
  const snapOrder = JSON.parse(JSON.stringify(proto.data.spaceOrder));
  const snapFavs = proto.data.favorites.slice();
  const removed = collectSubtree(id);
  for (const rid of removed) delete proto.data.pages[rid];
  for (const spaceId of Object.keys(proto.data.spaceOrder)) {
    proto.data.spaceOrder[spaceId] = proto.data.spaceOrder[spaceId].filter((pid) => !removed.includes(pid));
  }
  proto.data.favorites = proto.data.favorites.filter((fid) => !removed.includes(fid));
  proto.sidebar.render();
  proto.toast.show("Page deleted", () => {
    proto.data.pages = snapPages;
    proto.data.spaceOrder = snapOrder;
    proto.data.favorites = snapFavs;
    proto.sidebar.render();
  });
});

proto.onAction("add-subpage", "sidebar-page", (row) => {
  const parent = proto.data.pages[row.dataset.id];
  const id = proto.newId("page");
  proto.data.pages[id] = { id, title: "New page", space: parent.space, parent: parent.id, children: [], type: "page" };
  parent.children.push(id);
  proto.sidebar.render();
});

proto.onAction("new-page", "space", (row) => {
  const spaceId = row.dataset.id;
  const id = proto.newId("page");
  proto.data.pages[id] = { id, title: "New page", space: spaceId, parent: null, children: [], type: "page" };
  proto.data.spaceOrder[spaceId].push(id);
  proto.sidebar.render();
});

proto.onAction("new-page", "sidebar-page", (row) => {
  const spaceId = proto.data.pages[row.dataset.id].space;
  const id = proto.newId("page");
  proto.data.pages[id] = { id, title: "New page", space: spaceId, parent: null, children: [], type: "page" };
  proto.data.spaceOrder[spaceId].push(id);
  proto.sidebar.render();
});

function collectSubtree(id) {
  const out = [id];
  for (const child of proto.data.pages[id].children) out.push(...collectSubtree(child));
  return out;
}

// Replace the element's label with a text field; Enter or blur saves, Escape cancels.
proto.inlineEdit = function (el, value, save) {
  const label = el.querySelector(".row-label, .view-label, .cell-name, .tag-label");
  if (!label) return;
  const input = document.createElement("input");
  input.value = value;
  let settled = false;
  const done = (commit) => {
    if (settled) return;
    settled = true;
    save(commit ? input.value.trim() : "");
  };
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") done(true);
    if (e.key === "Escape") done(false);
    e.stopPropagation();
  });
  input.addEventListener("blur", () => done(true));
  label.replaceWith(input);
  input.focus();
  input.select();
};

document.addEventListener("DOMContentLoaded", () => proto.frame.init());