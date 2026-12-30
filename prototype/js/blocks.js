// Page blocks: rendering, handles, block menu actions, selection (spec §5).
window.proto = window.proto || {};

function esc(s) {
  return String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}
proto.esc = esc;

const PLACEHOLDER_IMG =
  "data:image/svg+xml;utf8," +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="480" height="200">' +
      '<rect width="480" height="200" rx="8" fill="#eeece9"/>' +
      '<path d="M0 150 120 90 220 140 330 60 480 130 V200 H0 Z" fill="#2f62d8" opacity="0.35"/>' +
      '<text x="16" y="30" font-family="sans-serif" font-size="14" fill="#66625d">Backup layout</text></svg>',
  );

const STATIC_TABLE =
  "<table><thead><tr><th>Service</th><th>Where</th><th>How often</th></tr></thead>" +
  "<tbody>" +
  "<tr><td>Jellyfin</td><td>NUC</td><td>Daily</td></tr>" +
  "<tr><td>Pi-hole</td><td>Raspberry Pi</td><td>Daily</td></tr>" +
  "<tr><td>Vaultwarden</td><td>NUC</td><td>Hourly</td></tr>" +
  "</tbody></table>";

proto.blocks = {
  container: null,
  anchor: null,

  init(container, dataBlocks) {
    this.container = container;
    for (const b of dataBlocks) container.appendChild(this.render(b.type, b));
    container.addEventListener("click", (e) => this.onClick(e));
    this.registerActions();
  },

  render(type, payload = {}) {
    const el = document.createElement("div");
    el.className = "block blk-" + type;
    el.dataset.block = "";
    el.dataset.type = type;

    const noMenu = type === "table" || type === "image";
    if (!noMenu) {
      el.dataset.target = "block";
      const handle = document.createElement("button");
      handle.className = "more block-handle";
      handle.dataset.more = "block";
      handle.textContent = "⋯";
      el.appendChild(handle);
    }

    const body = document.createElement("div");
    body.className = "block-body";
    const text = esc(payload.text || "");
    switch (type) {
      case "h1":
      case "h2":
      case "h3":
        body.innerHTML = `<${type}>${text}</${type}>`;
        break;
      case "text":
        body.innerHTML = payload.html || text;
        break;
      case "bulleted":
        body.innerHTML = `<ul><li>${text}</li></ul>`;
        break;
      case "numbered":
        body.innerHTML = `<ol><li>${text}</li></ol>`;
        break;
      case "todo":
        body.innerHTML = `<label class="todo"><input type="checkbox" /> ${text}</label>`;
        break;
      case "quote":
        body.innerHTML = `<blockquote>${text}</blockquote>`;
        break;
      case "callout":
        body.innerHTML = `<div class="callout">${text}</div>`;
        break;
      case "toggle":
        body.innerHTML = `<details><summary>${text}</summary><div class="toggle-inner">${esc(payload.inner || "")}</div></details>`;
        break;
      case "code": {
        el.dataset.language = payload.language || "plain";
        body.innerHTML = '<div class="code-head"></div><pre><code></code></pre>';
        this.setupCode(el, body, payload.lines || []);
        break;
      }
      case "divider":
        body.innerHTML = "<hr />";
        break;
      case "table":
        body.innerHTML = STATIC_TABLE;
        break;
      case "image":
        body.innerHTML = `<img data-target="image" src="${PLACEHOLDER_IMG}" alt="Placeholder image" width="480" height="200" />`;
        break;
    }
    el.appendChild(body);
    return el;
  },

  // ---- selection ----
  selectedEls() {
    return [...this.container.querySelectorAll("[data-block].selected")];
  },

  clearSelection() {
    for (const el of this.selectedEls()) el.classList.remove("selected");
    this.anchor = null;
  },

  // actions apply to the selection when the target is part of it
  targetsFor(t) {
    const sel = this.selectedEls();
    return sel.includes(t) && sel.length ? sel : [t];
  },

  onClick(e) {
    if (e.target.closest("[data-more]")) return;
    const b = e.target.closest("[data-block]");
    if (!b) return;
    if (e.shiftKey && this.anchor) {
      const all = [...this.container.querySelectorAll("[data-block]")];
      const [a, z] = [all.indexOf(this.anchor), all.indexOf(b)].sort((x, y) => x - y);
      this.clearSelection();
      for (const el of all.slice(a, z + 1)) el.classList.add("selected");
    } else {
      this.clearSelection();
      b.classList.add("selected");
      this.anchor = b;
    }
  },

  setupCode(el, body, lines) {
    const head = body.querySelector(".code-head");
    const codeEl = body.querySelector("code");
    const select = document.createElement("select");
    select.dataset.control = "language";
    select.setAttribute("aria-label", "Language");
    for (const l of ["bash", "go", "json", "yaml", "typescript", "plain"]) {
      const opt = document.createElement("option");
      opt.value = l;
      opt.textContent = l === "plain" ? "Plain text" : l;
      select.appendChild(opt);
    }
    select.value = el.dataset.language;
    head.appendChild(select);
    const paint = () => {
      codeEl.innerHTML = proto.inline.highlight(lines.join("\n"), el.dataset.language);
    };
    select.addEventListener("change", () => {
      el.dataset.language = select.value;
      paint();
    });
    paint();
  },

  // ---- menu actions ----
  turnInto(els, type) {
    for (const el of els) {
      if (el.dataset.type === "table" || el.dataset.type === "image") continue;
      const body = el.querySelector(".block-body");
      const codeEl = body && body.querySelector("code");
      const payload = {
        text: codeEl ? "" : body ? body.textContent : "",
        html: body ? body.innerHTML : "",
        inner: body && body.querySelector(".toggle-inner") ? body.querySelector(".toggle-inner").innerHTML : "",
        lines: codeEl ? codeEl.textContent.split("\n") : [],
        language: el.dataset.language || "plain",
      };
      el.replaceWith(this.render(type, payload));
    }
    this.clearSelection();
  },

  duplicate(els) {
    for (const el of els) el.after(el.cloneNode(true));
    this.clearSelection();
  },

  move(target, dir) {
    for (const el of this.targetsFor(target)) {
      if (dir === "up" && el.previousElementSibling) el.previousElementSibling.before(el);
      if (dir === "down" && el.nextElementSibling) el.nextElementSibling.after(el);
    }
  },

  deleteBlocks(target) {
    const els = this.targetsFor(target);
    const spots = els.map((el) => [el, el.nextElementSibling]);
    for (const el of els) el.remove();
    this.clearSelection();
    proto.toast.show("Block deleted", () => {
      for (const [el, next] of spots) {
        if (next) next.before(el);
        else this.container.appendChild(el);
      }
    });
  },

  registerActions() {
    const turnTypes = {
      "to-text": "text",
      "to-h1": "h1",
      "to-h2": "h2",
      "to-h3": "h3",
      "to-bulleted": "bulleted",
      "to-numbered": "numbered",
      "to-todo": "todo",
      "to-quote": "quote",
      "to-callout": "callout",
      "to-toggle": "toggle",
      "to-code": "code",
    };
    for (const [id, type] of Object.entries(turnTypes)) {
      proto.onAction(id, "block", (t) => this.turnInto(this.targetsFor(t), type));
    }
    proto.onAction("duplicate", "block", (t) => this.duplicate(this.targetsFor(t)));
    proto.onAction("move-up", "block", (t) => this.move(t, "up"));
    proto.onAction("move-down", "block", (t) => this.move(t, "down"));
    proto.onAction("delete", "block", (t) => this.deleteBlocks(t));
  },
};