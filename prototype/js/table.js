// Table blocks: row and column handles and their menu actions (spec §4.1, §5).
window.proto = window.proto || {};

proto.table = {
  init() {
    for (const b of document.querySelectorAll('[data-block][data-type="table"]')) this.refresh(b);
  },

  handle(kind, ds) {
    const b = document.createElement("button");
    b.className = "more cell-more";
    b.dataset.more = kind;
    b.dataset.target = kind;
    Object.assign(b.dataset, ds);
    b.textContent = "⋯";
    return b;
  },

  // re-add handles with fresh indexes
  refresh(block) {
    for (const h of block.querySelectorAll(".cell-more")) h.remove();
    const table = block.querySelector("table");
    [...table.querySelectorAll("thead th")].forEach((th, j) => th.prepend(this.handle("table-col", { col: j })));
    [...table.querySelectorAll("tbody tr")].forEach((tr, i) => {
      const first = tr.cells[0];
      if (first) first.prepend(this.handle("table-row", { row: i }));
    });
  },

  ctx(btn) {
    return {
      block: btn.closest('[data-block]'),
      row: Number(btn.dataset.row),
      col: btn.dataset.col === undefined ? -1 : Number(btn.dataset.col),
    };
  },

  insertRow(block, i, below) {
    const rows = [...block.querySelectorAll("tbody tr")];
    const n = rows[0] ? rows[0].cells.length : block.querySelectorAll("thead th").length;
    const tr = document.createElement("tr");
    for (let k = 0; k < n; k++) tr.appendChild(document.createElement("td"));
    if (below) rows[i].after(tr);
    else rows[i].before(tr);
    this.refresh(block);
  },

  moveRow(block, i, dir) {
    const rows = [...block.querySelectorAll("tbody tr")];
    const j = dir === "up" ? i - 1 : i + 1;
    if (j < 0 || j >= rows.length) return;
    if (dir === "up") rows[i].before(rows[j]);
    else rows[j].after(rows[i]);
    this.refresh(block);
  },

  deleteRow(block, i) {
    const rows = [...block.querySelectorAll("tbody tr")];
    rows[i].remove();
    this.refresh(block);
  },

  insertCol(block, j, right) {
    const at = right ? j + 1 : j;
    for (const tr of block.querySelectorAll("table tr")) {
      const cell = document.createElement(tr.parentElement.tagName === "THEAD" ? "th" : "td");
      const ref = tr.cells[at];
      if (ref) tr.insertBefore(cell, ref);
      else tr.appendChild(cell);
    }
    this.refresh(block);
  },

  moveCol(block, j, dir) {
    const k = dir === "left" ? j - 1 : j + 1;
    if (k < 0) return;
    for (const tr of block.querySelectorAll("table tr")) {
      if (k >= tr.cells.length) continue;
      if (k > j) tr.insertBefore(tr.cells[j], tr.cells[k].nextSibling);
      else tr.insertBefore(tr.cells[k], tr.cells[j]);
    }
    this.refresh(block);
  },

  align(block, j, value) {
    for (const tr of block.querySelectorAll("table tr")) {
      const cell = tr.cells[j];
      if (cell) cell.style.textAlign = value;
    }
  },

  deleteCol(block, j) {
    for (const tr of block.querySelectorAll("table tr")) {
      if (tr.cells[j]) tr.deleteCell(j);
    }
    this.refresh(block);
  },

  registerActions() {
    proto.onAction("insert-row-above", "table-row", (btn) => {
      const { block, row } = this.ctx(btn);
      this.insertRow(block, row, false);
    });
    proto.onAction("insert-row-below", "table-row", (btn) => {
      const { block, row } = this.ctx(btn);
      this.insertRow(block, row, true);
    });
    proto.onAction("move-row-up", "table-row", (btn) => {
      const { block, row } = this.ctx(btn);
      this.moveRow(block, row, "up");
    });
    proto.onAction("move-row-down", "table-row", (btn) => {
      const { block, row } = this.ctx(btn);
      this.moveRow(block, row, "down");
    });
    proto.onAction("delete-row", "table-row", (btn) => {
      const { block, row } = this.ctx(btn);
      this.deleteRow(block, row);
    });
    proto.onAction("insert-col-left", "table-col", (btn) => {
      const { block, col } = this.ctx(btn);
      this.insertCol(block, col, false);
    });
    proto.onAction("insert-col-right", "table-col", (btn) => {
      const { block, col } = this.ctx(btn);
      this.insertCol(block, col, true);
    });
    proto.onAction("move-col-left", "table-col", (btn) => {
      const { block, col } = this.ctx(btn);
      this.moveCol(block, col, "left");
    });
    proto.onAction("move-col-right", "table-col", (btn) => {
      const { block, col } = this.ctx(btn);
      this.moveCol(block, col, "right");
    });
    for (const a of ["left", "center", "right"]) {
      proto.onAction(`align-${a}`, "table-col", (btn) => {
        const { block, col } = this.ctx(btn);
        this.align(block, col, a);
      });
    }
    proto.onAction("delete-col", "table-col", (btn) => {
      const { block, col } = this.ctx(btn);
      this.deleteCol(block, col);
    });
  },
};

document.addEventListener("DOMContentLoaded", () => {
  proto.table.init();
  proto.table.registerActions();
});