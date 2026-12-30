// The space home screen, two variants (spec §10).
window.proto = window.proto || {};

proto.space = {
  variant: "a",

  render() {
    const screen = document.querySelector('[data-screen="space"]');
    screen.dataset.variant = this.variant;
    screen.textContent = "";
    const d = proto.data.spaceHome;

    const header = document.createElement("div");
    header.className = "space-header";
    header.innerHTML = `<span class="space-icon">${proto.icon("folder")}</span><h1 class="page-title">${proto.esc(d.name)}</h1>`;
    const variantBtn = document.createElement("button");
    variantBtn.className = "ctl";
    variantBtn.dataset.control = "variant";
    variantBtn.textContent = "Switch layout";
    variantBtn.addEventListener("click", () => {
      this.variant = this.variant === "a" ? "b" : "a";
      this.render();
    });
    header.appendChild(variantBtn);
    screen.appendChild(header);

    if (this.variant === "a") {
      const desc = document.createElement("p");
      desc.className = "space-desc";
      desc.textContent = d.description;
      screen.appendChild(desc);

      screen.appendChild(this.sectionTitle("Recently edited"));
      const list = document.createElement("div");
      for (const r of d.recent) {
        const rowEl = document.createElement("div");
        rowEl.className = "recent-row";
        rowEl.innerHTML =
          `<span>${proto.esc(r.title)}</span><span class="muted">${proto.esc(r.who)} · ${proto.esc(r.when)}</span>`;
        list.appendChild(rowEl);
      }
      screen.appendChild(list);

      screen.appendChild(this.sectionTitle("Pages"));
      const pages = document.createElement("div");
      for (const { title, isCollection } of this.topPages()) {
        const rowEl = document.createElement("div");
        rowEl.className = "recent-row";
        rowEl.innerHTML = `<span>${proto.icon(isCollection ? "table" : "page")}</span><span>${proto.esc(title)}</span>`;
        pages.appendChild(rowEl);
      }
      screen.appendChild(pages);
    } else {
      const cards = document.createElement("div");
      cards.className = "cards";
      for (const r of d.recent.slice(0, 4)) {
        const card = document.createElement("div");
        card.className = "card";
        card.innerHTML =
          `<div class="card-title">${proto.esc(r.title)}</div>` +
          `<div class="card-first">${proto.esc(r.first)}</div>` +
          `<div class="muted card-when">${proto.esc(r.when)}</div>`;
        cards.appendChild(card);
      }
      screen.appendChild(cards);

      screen.appendChild(this.sectionTitle("Pages"));
      const pages = document.createElement("div");
      pages.className = "pages-2col";
      for (const { title, children } of this.topPages()) {
        const rowEl = document.createElement("div");
        rowEl.className = "recent-row";
        const count = children ? ` · ${children} ${children === 1 ? "page" : "pages"}` : "";
        rowEl.innerHTML = `<span>${proto.esc(title)}<span class="muted">${count}</span></span>`;
        pages.appendChild(rowEl);
      }
      screen.appendChild(pages);
    }
  },

  sectionTitle(text) {
    const el = document.createElement("div");
    el.className = "side-section";
    el.textContent = text;
    return el;
  },

  topPages() {
    const d = proto.data;
    return d.spaceOrder.homelab.map((id) => {
      const page = d.pages[id];
      return { title: page.title, isCollection: page.type === "collection", children: page.children.length };
    });
  },

  init() {
    this.render();
  },
};

document.addEventListener("DOMContentLoaded", () => proto.space.init());