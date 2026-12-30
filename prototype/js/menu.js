// One menu component draws every menu (spec §4).
window.proto = window.proto || {};

proto.menu = {
  open(contentKey, dataMenu, targetEl, x, y, keepOpen) {
    const ids = proto.actions.availableIds(contentKey, targetEl);
    if (!ids.length) return null;
    if (!keepOpen) this.closeAll();

    const el = document.createElement("div");
    el.className = "menu";
    el.setAttribute("role", "menu");
    el.dataset.menu = dataMenu;
    el._target = targetEl;

    for (const id of ids) {
      if (id === "-") {
        const sep = document.createElement("div");
        sep.className = "menu-sep";
        el.appendChild(sep);
        continue;
      }
      const def = proto.actions.defs[id] || {};
      const btn = document.createElement("button");
      btn.className = "menu-item" + (def.danger ? " danger" : "");
      btn.setAttribute("role", "menuitem");
      btn.dataset.action = id;
      if (def.submenu) {
        btn.dataset.submenu = def.submenu;
        // opening on hover saves a click (owner feedback)
        btn.addEventListener("mouseenter", () => this.openSubmenu(btn));
      }
      if (def.control) btn.dataset.control = def.control;
      btn.innerHTML =
        (def.icon ? proto.icon(def.icon) : '<span class="menu-icon"></span>') +
        `<span>${proto.actions.label(id, targetEl)}</span>`;
      if (def.submenu) btn.insertAdjacentHTML("beforeend", `<span class="menu-chev">${proto.icon("chevRight")}</span>`);
      const shortcut = def.shortcut;
      if (shortcut) {
        const span = document.createElement("span");
        span.dataset.shortcut = "";
        span.textContent = proto.actions.formatShortcut(shortcut);
        btn.appendChild(span);
      }
      el.appendChild(btn);
    }

    document.getElementById("menu-layer").appendChild(el);
    this.clamp(el, x, y);
    const first = el.querySelector('[role="menuitem"]');
    if (first) first.focus();
    return el;
  },

  clamp(el, x, y) {
    const r = el.getBoundingClientRect();
    let left = x;
    let top = y;
    if (left + r.width > window.innerWidth - 4) left = window.innerWidth - r.width - 4;
    if (top + r.height > window.innerHeight - 4) top = window.innerHeight - r.height - 4;
    el.style.left = Math.max(4, left) + "px";
    el.style.top = Math.max(4, top) + "px";
  },

  openFromMore(btn) {
    const kind = btn.dataset.more;
    const r = btn.getBoundingClientRect();
    if (kind === "page-top") {
      const row = document.querySelector(
        `[data-target="sidebar-page"][data-id="${proto.data.currentPage}"]`,
      );
      this.open("page-top", "sidebar-page", row || btn, r.left, r.bottom + 4);
      return;
    }
    const target = btn.closest("[data-target]") || btn.closest("[data-block]") || btn;
    this.open(kind, kind, target, r.left, r.bottom + 4);
  },

  openSubmenu(itemBtn) {
    const el = itemBtn.closest('[role="menu"]');
    if (!el) return;
    const sub = itemBtn.dataset.submenu;
    if (document.querySelector(`#menu-layer [data-menu="${sub}"]`)) return; // already open
    const r = itemBtn.getBoundingClientRect();
    this.open(sub, sub, el._target, r.right - 6, r.top - 5, true);
  },

  activate(itemBtn) {
    const el = itemBtn.closest('[role="menu"]');
    if (!el) return;
    if (itemBtn.dataset.submenu) {
      this.openSubmenu(itemBtn); // stays open if hover already opened it
      return;
    }
    proto.actions.run(itemBtn.dataset.action, el._target);
    this.closeAll();
  },

  closeAll() {
    for (const el of document.querySelectorAll("#menu-layer [role='menu']")) el.remove();
  },

  // hide ⋯ buttons whose menu has no remaining action (spec §7)
  refreshMoreButtons() {
    for (const btn of document.querySelectorAll("[data-more]")) {
      const kind = btn.dataset.more;
      let content;
      let target;
      if (kind === "page-top") {
        content = "page-top";
        target = document.querySelector(
          `[data-target="sidebar-page"][data-id="${proto.data.currentPage}"]`,
        );
      } else {
        content = kind;
        target = btn.closest("[data-target]") || btn.closest("[data-block]") || btn;
      }
      if (!proto.actions.menus[content]) {
        btn.hidden = true;
        continue;
      }
      btn.hidden = !proto.actions.availableIds(content, target).length;
    }
  },

  init() {
    document.addEventListener("click", (e) => {
      const itemBtn = e.target.closest('[role="menuitem"]');
      if (itemBtn) {
        this.activate(itemBtn);
        return;
      }
      const moreBtn = e.target.closest("[data-more]");
      if (moreBtn) {
        e.preventDefault();
        this.openFromMore(moreBtn);
        return;
      }
      this.closeAll();
    });

    document.addEventListener("contextmenu", (e) => {
      if (e.shiftKey) return; // let the browser show its own menu
      if (e.target.closest('[role="menu"]')) return;
      const t = e.target.closest("[data-target]");
      if (!t) return;
      const content = proto.actions.contentForTarget(t.dataset.target);
      if (!content) return;
      if (!proto.actions.availableIds(content, t).length) return;
      e.preventDefault();
      this.open(content, content, t, e.clientX, e.clientY);
    });

    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") {
        this.closeAll();
        return;
      }
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
      const menu = document.activeElement && document.activeElement.closest('[role="menu"]');
      if (!menu) return;
      e.preventDefault();
      const items = [...menu.querySelectorAll('[role="menuitem"]')];
      const i = items.indexOf(document.activeElement);
      const next = e.key === "ArrowDown" ? i + 1 : i - 1;
      const item = items[(next + items.length) % items.length];
      if (item) item.focus();
    });
  },
};

document.addEventListener("DOMContentLoaded", () => proto.menu.init());