// Inline SVG icons, 16px, stroke=currentColor, stroke-width 1.75, no fill (spec §1).
window.proto = window.proto || {};

const ICON_PATHS = {
  more: '<circle cx="3.2" cy="8" r="0.9"/><circle cx="8" cy="8" r="0.9"/><circle cx="12.8" cy="8" r="0.9"/>',
  menu: '<path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11"/>',
  search: '<circle cx="7" cy="7" r="4.2"/><path d="M10.2 10.2 13.5 13.5"/>',
  page: '<path d="M4 2.5h5.5L12.5 5.5v8h-8.5z"/><path d="M9.5 2.5v3h3"/>',
  table: '<rect x="2.5" y="3" width="11" height="10" rx="1"/><path d="M2.5 6.5h11M6.5 6.5v6.5"/>',
  star: '<path d="m8 2.5 1.7 3.5 3.8.5-2.8 2.7.7 3.8L8 11.2 4.6 13l.7-3.8L2.5 6.5l3.8-.5z"/>',
  clock: '<circle cx="8" cy="8" r="5.5"/><path d="M8 5v3.2l2.2 1.3"/>',
  plus: '<path d="M8 3.5v9M3.5 8h9"/>',
  trash: '<path d="M3 4.5h10M6.5 4.5v-1.5h3v1.5M4.5 4.5l.7 9h5.6l.7-9"/>',
  copy: '<rect x="5.5" y="5.5" width="8" height="8" rx="1"/><path d="M10.5 3.5h-8v8"/>',
  folder: '<path d="M2.5 4.5h4l1.5 2h5.5v7h-11z"/>',
  settings:
    '<circle cx="8" cy="8" r="2.2"/><path d="M8 2.5v2M8 11.5v2M2.5 8h2M11.5 8h2M4.2 4.2l1.4 1.4M10.4 10.4l1.4 1.4M11.8 4.2l-1.4 1.4M5.6 10.4l-1.4 1.4"/>',
  chevRight: '<path d="m6 3.5 4.5 4.5L6 12.5"/>',
  chevDown: '<path d="m3.5 6 4.5 4.5L12.5 6"/>',
  arrowUp: '<path d="M8 13V3M4 7l4-4 4 4"/>',
  arrowDown: '<path d="M8 3v10M4 9l4 4 4-4"/>',
  link: '<path d="M6.5 9.5 9.5 6.5"/><path d="M7 4.8 8.6 3.2a2.8 2.8 0 0 1 4 4L11 8.8M9 11.2l-1.6 1.6a2.8 2.8 0 0 1-4-4L5 7.2"/>',
  image: '<rect x="2.5" y="3" width="11" height="10" rx="1"/><circle cx="6" cy="6.5" r="1"/><path d="m3 12 3.5-3.5 2.5 2.5 2-2L13.5 11"/>',
  download: '<path d="M8 3v7M5 7.5 8 10.5 11 7.5M3.5 13h9"/>',
  external: '<path d="M9.5 3h3.5v3.5M13 3 7.5 8.5M11 9v4H3V5h4"/>',
  history: '<path d="M3.5 5.5A5.5 5.5 0 1 1 2.5 8"/><path d="M3 2.5v3h3M8 5.5V8l2 1.5"/>',
  type: '<path d="M3.5 12.5 8 3.5l4.5 9M5.3 9h5.4"/>',
  undo: '<path d="M4 6.5h6a3.5 3.5 0 0 1 0 7H7"/><path d="M6.5 4 4 6.5 6.5 9"/>',
  check: '<path d="m3.5 8.5 3 3 6-7"/>',
  export: '<path d="M8 10.5v-7M5 6l3-3 3 3M3.5 9.5v3.5h9V9.5"/>',
  import: '<path d="M8 3.5v7M5 8l3 3 3-3M3.5 9.5v3.5h9V9.5"/>',
  eye: '<path d="M2 8s2.5-4 6-4 6 4 6 4-2.5 4-6 4-6-4-6-4z"/><circle cx="8" cy="8" r="1.6"/>',
  user: '<circle cx="8" cy="5.5" r="2.5"/><path d="M3 13.5c.8-2.5 2.6-3.7 5-3.7s4.2 1.2 5 3.7"/>',
  moon: '<path d="M13 9.5A5.5 5.5 0 0 1 6.5 3 5.5 5.5 0 1 0 13 9.5z"/>',
  lock: '<rect x="3.5" y="7" width="9" height="6" rx="1"/><path d="M5.5 7V5.5a2.5 2.5 0 0 1 5 0V7"/>',
};

proto.icon = function (name) {
  const path = ICON_PATHS[name] || ICON_PATHS.page;
  return (
    '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" ' +
    'stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    path +
    "</svg>"
  );
};

// An icon-only ⋯ button with an accessible name (spec §9).
proto.moreButton = function (kind, label) {
  const b = document.createElement("button");
  b.className = "more";
  b.dataset.more = kind;
  b.setAttribute("aria-label", label || "Actions");
  b.innerHTML = proto.icon("more");
  return b;
};

// Tooltips for icon-only buttons, on hover and keyboard focus.
proto.tooltip = {
  el: null,
  show(btn) {
    this.hide();
    const el = document.createElement("div");
    el.className = "tooltip";
    el.setAttribute("role", "tooltip");
    el.textContent = btn.getAttribute("aria-label") || "";
    document.body.appendChild(el);
    const r = btn.getBoundingClientRect();
    const left = Math.max(8, Math.min(r.left, window.innerWidth - el.offsetWidth - 8));
    el.style.left = left + "px";
    el.style.top = r.bottom + 6 + "px";
    this.el = el;
  },
  hide() {
    if (this.el) {
      this.el.remove();
      this.el = null;
    }
  },
};

function tooltipTarget(e) {
  const b = e.target.closest && e.target.closest("button");
  if (b && !b.textContent.trim() && b.getAttribute("aria-label")) return b;
  return null;
}
document.addEventListener("mouseover", (e) => {
  const b = tooltipTarget(e);
  if (b) proto.tooltip.show(b);
});
document.addEventListener("mouseout", (e) => {
  if (tooltipTarget(e)) proto.tooltip.hide();
});
document.addEventListener("focusin", (e) => {
  const b = tooltipTarget(e);
  if (b) proto.tooltip.show(b);
});
document.addEventListener("focusout", () => proto.tooltip.hide());