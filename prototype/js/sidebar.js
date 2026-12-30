// Sidebar frame: workspace, search, favorites, recents, spaces, trash, settings (spec §3).
window.proto = window.proto || {};

proto.sidebar = {
  row(kind, id, label, level) {
    const el = document.createElement("div");
    el.className = "row" + (level ? " lvl" + level : "");
    el.dataset.target = kind;
    if (id) el.dataset.id = id;
    const span = document.createElement("span");
    span.className = "row-label";
    span.textContent = label;
    el.appendChild(span);
    if (kind !== "space-static") {
      const more = document.createElement("button");
      more.className = "more";
      more.dataset.more = kind;
      more.textContent = "⋯";
      el.appendChild(more);
    }
    return el;
  },

  staticRow(label) {
    const el = document.createElement("div");
    el.className = "row";
    const span = document.createElement("span");
    span.className = "row-label";
    span.textContent = label;
    el.appendChild(span);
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

    side.appendChild(this.staticRow("Search"));
    side.appendChild(this.section("Favorites"));
    for (const id of d.favorites) side.appendChild(this.row("favorite", id, d.pages[id].title));
    side.appendChild(this.section("Recent"));
    for (const id of d.recents) side.appendChild(this.row("recent", id, d.pages[id].title));

    side.appendChild(this.section("Spaces"));
    for (const spaceId of Object.keys(d.spaces)) {
      side.appendChild(this.row("space", spaceId, d.spaces[spaceId].name));
      this.renderPages(side, d.spaceOrder[spaceId], 1);
    }

    side.appendChild(this.staticRow("Trash"));
    side.appendChild(this.staticRow("Settings"));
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
  init() {
    proto.sidebar.render();

    document.querySelector('[data-control="theme"]').addEventListener("click", (e) => {
      const dark = document.documentElement.classList.toggle("dark");
      e.currentTarget.setAttribute("aria-pressed", String(dark));
    });

    document.querySelector('[data-control="readonly"]').addEventListener("click", (e) => {
      const on = document.documentElement.classList.toggle("readonly");
      e.currentTarget.setAttribute("aria-pressed", String(on));
    });

    document.querySelector('[data-control="sidebar"]').addEventListener("click", () => {
      document.documentElement.classList.toggle("sidebar-open");
    });

    proto.router.init();
  },
};

document.addEventListener("DOMContentLoaded", () => proto.frame.init());