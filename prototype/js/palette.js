// The command palette (spec §7).
window.proto = window.proto || {};

proto.palette = {
  items: ["new-page", "search", "move", "duplicate", "export", "history", "publish"],
  el: null,
  input: null,

  init() {
    const el = document.createElement("div");
    el.className = "palette";
    el.dataset.palette = "";
    el.hidden = true;

    this.input = document.createElement("input");
    this.input.type = "text";
    this.input.placeholder = "Search or run a command";
    this.input.setAttribute("aria-label", "Search");
    el.appendChild(this.input);

    for (const id of this.items) {
      const def = proto.actions.defs[id] || {};
      const btn = document.createElement("button");
      btn.className = "palette-item";
      btn.dataset.action = id;
      btn.innerHTML = (def.icon ? proto.icon(def.icon) : "") + `<span>${proto.actions.label(id)}</span>`;
      el.appendChild(btn);
    }

    el.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-action]");
      if (!btn) return;
      this.run(btn.dataset.action);
    });
    this.input.addEventListener("input", () => this.filter());
    this.input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        const first = el.querySelector(".palette-item:not([hidden])");
        if (first) this.run(first.dataset.action);
      }
      if (e.key === "Escape") this.close();
    });

    document.getElementById("overlay-layer").appendChild(el);
    this.el = el;

    document.addEventListener("keydown", (e) => this.onKeydown(e));
    this.registerActions();
  },

  onKeydown(e) {
    if (!(e.metaKey || e.ctrlKey)) return;
    const k = e.key.toLowerCase();
    if (k === "k") {
      // with text selected, ⌘K opens the link dialog instead
      const sel = getSelection();
      if (sel && !sel.isCollapsed && proto.inline.blockForSelection()) return;
      e.preventDefault();
      if (this.el.hidden) this.open();
      else this.close();
    } else if (k === "p") {
      e.preventDefault();
      this.open();
    }
  },

  open() {
    for (const btn of this.el.querySelectorAll(".palette-item")) {
      const def = proto.actions.defs[btn.dataset.action] || {};
      btn.hidden = proto.actions.readOnly() && !!def.edits;
    }
    this.input.value = "";
    this.el.hidden = false;
    this.input.focus();
  },

  close() {
    this.el.hidden = true;
  },

  filter() {
    const q = this.input.value.trim().toLowerCase();
    for (const btn of this.el.querySelectorAll(".palette-item")) {
      const def = proto.actions.defs[btn.dataset.action] || {};
      const editsHidden = proto.actions.readOnly() && !!def.edits;
      btn.hidden = editsHidden || !btn.textContent.trim().toLowerCase().includes(q);
    }
  },

  target() {
    return document.querySelector(`[data-target="sidebar-page"][data-id="${proto.data.currentPage}"]`);
  },

  run(id) {
    this.close();
    proto.actions.run(id, this.target());
  },

  registerActions() {
    proto.onAction("search", "*", () => proto.router.go("search"));
  },
};

document.addEventListener("DOMContentLoaded", () => proto.palette.init());