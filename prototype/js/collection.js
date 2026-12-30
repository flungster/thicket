// The collection screen (spec §6).
window.proto = window.proto || {};

proto.collection = {
  state: { empty: false, loading: false },

  render() {
    const screen = document.querySelector('[data-screen="collection"]');
    if (screen.dataset.rendered) return;
    const c = proto.data.collection;

    const title = document.createElement("h1");
    title.className = "page-title";
    title.textContent = c.title;
    screen.appendChild(title);

    const controls = document.createElement("div");
    controls.className = "screen-controls";
    for (const [name, label] of [
      ["empty-collection", "Empty state"],
      ["loading", "Loading state"],
    ]) {
      const btn = document.createElement("button");
      btn.className = "ctl";
      btn.dataset.control = name;
      btn.textContent = label;
      btn.setAttribute("aria-pressed", String(this.state[name === "loading" ? "loading" : "empty"]));
      btn.addEventListener("click", () => {
        const key = name === "loading" ? "loading" : "empty";
        this.state[key] = !this.state[key];
        if (this.state[key]) this.state[key === "empty" ? "loading" : "empty"] = false;
        this.rerender();
      });
      controls.appendChild(btn);
    }
    screen.appendChild(controls);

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

    if (this.state.loading) {
      for (let i = 0; i < 3; i++) {
        const tr = document.createElement("tr");
        for (let k = 0; k < 5; k++) {
          const td = document.createElement("td");
          const sk = document.createElement("div");
          sk.className = "sk";
          td.appendChild(sk);
          tr.appendChild(td);
        }
        body.appendChild(tr);
      }
    } else if (this.state.empty) {
      table.hidden = true;
      const empty = document.createElement("div");
      empty.className = "empty-state";
      empty.textContent = "Nothing here yet";
      screen.appendChild(empty);
    } else {
      for (const r of c.rows) this.renderRow(body, r);
    }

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
    tab.appendChild(proto.moreButton("view-tab", `${view.label} view`));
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
    tr.querySelector(".cell-more-col").appendChild(proto.moreButton("row", `${row.name} row`));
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