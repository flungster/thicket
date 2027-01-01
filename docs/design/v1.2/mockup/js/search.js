// The search screen (spec §10).
window.proto = window.proto || {};

proto.search = {
  state: { empty: false },

  render() {
    const screen = document.querySelector('[data-screen="search"]');
    if (screen.dataset.rendered) return;

    const title = document.createElement("h1");
    title.className = "page-title";
    title.textContent = "Search";
    screen.appendChild(title);

    const field = document.createElement("input");
    field.type = "search";
    field.className = "search-field";
    field.placeholder = "Search pages";
    field.setAttribute("aria-label", "Search pages");
    field.addEventListener("input", () => this.apply());
    screen.appendChild(field);

    const filters = document.createElement("div");
    filters.className = "filter-row";
    filters.appendChild(this.select("filter-space", [["", "All spaces"], ...Object.values(proto.data.spaces).map((s) => [s.id, s.name])]));
    filters.appendChild(this.select("filter-tag", [["", "All tags"], ...proto.data.tags.map((t) => [t.name, t.name])]));
    filters.appendChild(
      this.select("filter-updated", [
        ["", "Any time"],
        ["today", "Today"],
        ["week", "This week"],
        ["month", "This month"],
      ]),
    );
    for (const sel of filters.querySelectorAll("select")) sel.addEventListener("change", () => this.apply());
    screen.appendChild(filters);

    const controls = document.createElement("div");
    controls.className = "screen-controls";
    const emptyBtn = document.createElement("button");
    emptyBtn.className = "ctl";
    emptyBtn.dataset.control = "empty-search";
    emptyBtn.textContent = "Empty state";
    emptyBtn.setAttribute("aria-pressed", String(this.state.empty));
    emptyBtn.addEventListener("click", () => {
      this.state.empty = !this.state.empty;
      this.rerender();
    });
    controls.appendChild(emptyBtn);
    screen.appendChild(controls);

    const results = document.createElement("div");
    results.className = "results";
    for (const r of proto.data.searchResults) {
      const el = document.createElement("div");
      el.className = "result";
      el.dataset.result = "";
      el.dataset.space = r.space;
      el.dataset.tags = r.tags.join(",");
      el.dataset.days = String(r.days);
      el.innerHTML =
        `<div class="result-title">${proto.esc(r.title)}</div>` +
        `<div class="result-snippet muted">${proto.esc(r.snippet)}</div>` +
        `<div class="result-meta muted">${proto.esc(proto.data.spaces[r.space].name)}</div>`;
      results.appendChild(el);
    }
    screen.appendChild(results);

    if (this.state.empty) {
      const empty = document.createElement("div");
      empty.className = "empty-state";
      empty.textContent = "No results";
      screen.appendChild(empty);
    }

    screen.dataset.rendered = "1";
    this.apply();
  },

  select(control, options) {
    const sel = document.createElement("select");
    sel.dataset.control = control;
    sel.setAttribute("aria-label", control.replace("filter-", ""));
    for (const [value, label] of options) {
      const opt = document.createElement("option");
      opt.value = value;
      opt.textContent = label;
      sel.appendChild(opt);
    }
    return sel;
  },

  rerender() {
    const screen = document.querySelector('[data-screen="search"]');
    screen.textContent = "";
    delete screen.dataset.rendered;
    this.render();
  },

  apply() {
    const screen = document.querySelector('[data-screen="search"]');
    if (!screen.dataset.rendered) return;
    const q = (screen.querySelector(".search-field").value || "").trim().toLowerCase();
    const space = screen.querySelector('[data-control="filter-space"]').value;
    const tag = screen.querySelector('[data-control="filter-tag"]').value;
    const updated = screen.querySelector('[data-control="filter-updated"]').value;
    const limit = { today: 0, week: 7, month: 31 }[updated];

    for (const el of screen.querySelectorAll("[data-result]")) {
      const days = Number(el.dataset.days);
      const match =
        !this.state.empty &&
        (!q || el.textContent.toLowerCase().includes(q)) &&
        (!space || el.dataset.space === space) &&
        (!tag || el.dataset.tags.split(",").includes(tag)) &&
        (limit === undefined || days <= limit);
      el.hidden = !match;
    }
  },
};

document.addEventListener("DOMContentLoaded", () => proto.search.render());