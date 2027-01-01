// Hash router: one screen visible at a time (spec §3).
window.proto = window.proto || {};

proto.router = {
  screens: ["page", "collection", "space", "search", "tags"],

  init() {
    window.addEventListener("hashchange", () => this.show());
    this.show();
  },

  go(name) {
    location.hash = "#" + name;
  },

  show() {
    const name = location.hash.replace("#", "") || "page";
    for (const s of this.screens) {
      const el = document.querySelector(`[data-screen="${s}"]`);
      if (el) el.hidden = s !== name;
    }
    const crumbs = (proto.data.crumbs[name] || []).join(" / ");
    document.getElementById("crumbs").textContent = crumbs;
  },
};