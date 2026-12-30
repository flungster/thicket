// The collection screen (spec §6).
window.proto = window.proto || {};

proto.collection = {
  render() {
    const screen = document.querySelector('[data-screen="collection"]');
    if (screen.dataset.rendered) return;
    const c = proto.data.collection;

    const title = document.createElement("h1");
    title.className = "page-title";
    title.textContent = c.title;
    screen.appendChild(title);

    const tabs = document.createElement("div");
    tabs.className = "view-tabs";
    screen.appendChild(tabs);
    for (const v of c.views) this.renderTab(tabs, v);

    const table = document.createElement("table");
    table.className = "coll-table";
    table.innerHTML =
      "<thead><tr><th>Name</th><th>Status</th><th>Host</th><th>Updated</th><th></th></tr></thead>" +
      "<tbody></tbody>";
    screen.appendChild(table);
    const body = table.querySelector("tbody");
    for (const r of c.rows) this.renderRow(body, r);

    screen.dataset.rendered = "1";
  },

  renderTab(parent, view) {
    const tab = document.createElement("div");
    tab.className = "view-tab";
    tab.dataset.target = "view-tab";
    tab.dataset.id = view.id;
    if (view.id === proto.data.collection.views[0].id) tab.classList.add("active");
    const label = document.createElement("span");
    label.className = "view-label";
    label.textContent = view.label;
    tab.appendChild(label);
    const more = document.createElement("button");
    more.className = "more";
    more.dataset.more = "view-tab";
    more.textContent = "⋯";
    tab.appendChild(more);
    parent.appendChild(tab);
  },

  renderRow(parent, row) {
    const tr = document.createElement("tr");
    tr.dataset.target = "row";
    tr.dataset.id = row.id;
    tr.innerHTML =
      `<td class="cell-name">${proto.esc(row.name)}</td>` +
      `<td><select aria-label="Status">` +
      ["Todo", "Doing", "Done"].map((s) => `<option${s === row.status ? " selected" : ""}>${s}</option>`).join("") +
      "</select></td>" +
      `<td>${proto.esc(row.host)}</td><td>${proto.esc(row.updated)}</td>` +
      '<td class="cell-more-col"></td>';
    const more = document.createElement("button");
    more.className = "more";
    more.dataset.more = "row";
    more.textContent = "⋯";
    tr.querySelector(".cell-more-col").appendChild(more);
    parent.appendChild(tr);
  },

  registerActions() {
    proto.onAction("duplicate", "row", (tr) => {
      const id = tr.dataset.id;
      const rows = proto.data.collection.rows;
      const src = rows.find((r) => r.id === id);
      const copy = { ...src, id: proto.newId("row"), name: `${src.name} (copy)` };
      rows.splice(rows.indexOf(src) + 1, 0, copy);
      this.refreshRows();
    });
    proto.onAction("delete", "row", (tr) => {
      const next = tr.nextElementSibling;
      const clone = tr.cloneNode(true);
      tr.remove();
      proto.toast.show("Row deleted", () => {
        if (next) next.before(clone);
        else document.querySelector(".coll-table tbody").appendChild(clone);
      });
    });
    proto.onAction("rename", "view-tab", (tab) => {
      const id = tab.dataset.id;
      const view = proto.data.collection.views.find((v) => v.id === id);
      proto.inlineEdit(tab, view.label, (value) => {
        if (value) view.label = value;
        this.rerender();
      });
    });
    proto.onAction("duplicate", "view-tab", (tab) => {
      const id = tab.dataset.id;
      const views = proto.data.collection.views;
      const src = views.find((v) => v.id === id);
      views.splice(views.indexOf(src) + 1, 0, { id: proto.newId("view"), label: `${src.label} (copy)` });
      this.rerender();
    });
    proto.onAction("delete", "view-tab", (tab) => {
      const views = proto.data.collection.views;
      const i = views.findIndex((v) => v.id === tab.dataset.id);
      const removed = views.splice(i, 1)[0];
      this.rerender();
      proto.toast.show("View deleted", () => {
        views.splice(i, 0, removed);
        this.rerender();
      });
    });
  },

  rerender() {
    const screen = document.querySelector('[data-screen="collection"]');
    screen.textContent = "";
    delete screen.dataset.rendered;
    this.render();
  },

  refreshRows() {
    const body = document.querySelector(".coll-table tbody");
    body.textContent = "";
    for (const r of proto.data.collection.rows) this.renderRow(body, r);
  },
};

document.addEventListener("DOMContentLoaded", () => {
  proto.collection.render();
  proto.collection.registerActions();
});