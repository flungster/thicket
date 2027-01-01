// Tag management screen (spec §10).
window.proto = window.proto || {};

proto.tags = {
  render() {
    const screen = document.querySelector('[data-screen="tags"]');
    if (screen.dataset.rendered) return;

    const title = document.createElement("h1");
    title.className = "page-title";
    title.textContent = "Tags";
    screen.appendChild(title);

    const table = document.createElement("table");
    table.className = "coll-table";
    table.innerHTML = "<thead><tr><th>Tag</th><th>Pages</th><th></th></tr></thead><tbody></tbody>";
    screen.appendChild(table);

    const body = table.querySelector("tbody");
    for (const t of proto.data.tags) body.appendChild(this.renderRow(t));
    screen.dataset.rendered = "1";
  },

  renderRow(tag) {
    const tr = document.createElement("tr");
    tr.dataset.target = "tag";
    tr.dataset.name = tag.name;
    tr.innerHTML =
      `<td><span class="tag tag-label">${proto.esc(tag.name)}</span></td><td>${tag.count}</td><td class="cell-more-col"></td>`;
    tr.querySelector(".cell-more-col").appendChild(proto.moreButton("tag", `${tag.name} tag`));
    return tr;
  },

  rerender() {
    const screen = document.querySelector('[data-screen="tags"]');
    screen.textContent = "";
    delete screen.dataset.rendered;
    this.render();
  },

  openMergeDialog(sourceName) {
    proto.inline.closeDialog();
    const others = proto.data.tags.filter((t) => t.name !== sourceName);
    const dialog = document.createElement("div");
    dialog.className = "dialog";
    dialog.setAttribute("role", "dialog");
    dialog.dataset.dialog = "merge";
    dialog.innerHTML =
      `<label class="dialog-label">Merge “${proto.esc(sourceName)}” into` +
      `<select>${others.map((t) => `<option>${proto.esc(t.name)}</option>`).join("")}</select></label>` +
      '<div class="dialog-buttons"><button data-cancel>Cancel</button><button data-merge-button>Merge</button></div>';
    const select = dialog.querySelector("select");
    dialog.querySelector("[data-cancel]").addEventListener("click", () => this.closeDialog());
    dialog.querySelector("[data-merge-button]").addEventListener("click", () => {
      const dest = proto.data.tags.find((t) => t.name === select.value);
      const src = proto.data.tags.find((t) => t.name === sourceName);
      if (dest && src) {
        dest.count += src.count;
        proto.data.tags.splice(proto.data.tags.indexOf(src), 1);
      }
      this.closeDialog();
      this.rerender();
    });
    document.getElementById("overlay-layer").appendChild(dialog);
    select.focus();
  },

  closeDialog() {
    for (const el of document.querySelectorAll('[data-dialog="merge"]')) el.remove();
  },

  registerActions() {
    proto.onAction("rename", "tag", (tr) => {
      const name = tr.dataset.name;
      const tag = proto.data.tags.find((t) => t.name === name);
      proto.inlineEdit(tr, name, (value) => {
        if (value) {
          tag.name = value;
          tr.dataset.name = value;
        }
        this.rerender();
      });
    });
    proto.onAction("merge", "tag", (tr) => this.openMergeDialog(tr.dataset.name));
    proto.onAction("delete", "tag", (tr) => {
      const name = tr.dataset.name;
      const i = proto.data.tags.findIndex((t) => t.name === name);
      const removed = proto.data.tags.splice(i, 1)[0];
      this.rerender();
      proto.toast.show("Tag deleted", () => {
        proto.data.tags.splice(i, 0, removed);
        this.rerender();
      });
    });
  },
};

document.addEventListener("DOMContentLoaded", () => {
  proto.tags.render();
  proto.tags.registerActions();
});