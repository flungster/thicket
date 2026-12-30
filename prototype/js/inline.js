// Inline editing: selection toolbar, link dialog, paste, code highlighting (spec §4, §5).
window.proto = window.proto || {};

const LANGUAGES = ["bash", "go", "json", "yaml", "typescript", "plain"];
const KEYWORDS = {
  bash: ["restic", "if", "then", "fi", "for", "do", "done", "echo", "set", "export"],
  go: ["func", "package", "import", "return", "var", "const", "type", "if", "else", "for", "range"],
  json: ["true", "false", "null"],
  yaml: ["true", "false", "null"],
  typescript: ["const", "let", "function", "return", "import", "export", "interface", "type", "if", "else"],
  plain: [],
};

proto.inline = {
  savedRange: null,
  editingLink: null,
  toolbar: null,

  init() {
    this.buildToolbar();
    document.addEventListener("mouseup", () => this.onSelection());
    document.addEventListener("selectionchange", () => this.onSelection());
    document.addEventListener("keydown", (e) => this.onKeydown(e));
    document.addEventListener("paste", (e) => this.onPaste(e));
    this.registerActions();
  },

  buildToolbar() {
    const bar = document.createElement("div");
    bar.className = "sel-toolbar";
    bar.dataset.toolbar = "selection";
    bar.hidden = true;
    const buttons = [
      { id: "bold", html: "<b>B</b>", label: "Bold" },
      { id: "italic", html: "<i>I</i>", label: "Italic" },
      { id: "strike", html: "<s>S</s>", label: "Strikethrough" },
      { id: "code", html: "&lt;/&gt;", label: "Code" },
      { id: "link", html: proto.icon("link"), label: "Add link" },
      { id: "turn-into", html: proto.icon("type"), label: "Turn into" },
    ];
    for (const b of buttons) {
      const btn = document.createElement("button");
      btn.dataset.action = b.id;
      btn.setAttribute("aria-label", b.label);
      btn.title = b.label;
      btn.innerHTML = b.html;
      bar.appendChild(btn);
    }
    bar.addEventListener("mousedown", (e) => e.preventDefault());
    bar.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-action]");
      if (!btn) return;
      const block = this.blockForSelection();
      proto.actions.run(btn.dataset.action, block);
    });
    document.getElementById("overlay-layer").appendChild(bar);
    this.toolbar = bar;
  },

  blockForSelection() {
    const sel = getSelection();
    if (!sel || sel.rangeCount === 0) return null;
    let node = sel.anchorNode;
    if (node && node.nodeType === Node.TEXT_NODE) node = node.parentElement;
    return node && node.closest ? node.closest("[data-block]") : null;
  },

  onSelection() {
    const sel = getSelection();
    const inBlock = this.blockForSelection();
    if (!sel || sel.isCollapsed || !inBlock || sel.rangeCount === 0) {
      this.toolbar.hidden = true;
      return;
    }
    this.savedRange = sel.getRangeAt(0).cloneRange();
    const rect = this.savedRange.getBoundingClientRect();
    this.toolbar.hidden = false;
    const r = this.toolbar.getBoundingClientRect();
    let left = rect.left;
    if (left + r.width > window.innerWidth - 8) left = window.innerWidth - r.width - 8;
    this.toolbar.style.left = Math.max(8, left) + "px";
    this.toolbar.style.top = Math.max(8, rect.top - r.height - 6) + "px";
  },

  onKeydown(e) {
    if ((e.metaKey || e.ctrlKey) && !e.shiftKey && e.key.toLowerCase() === "k") {
      const sel = getSelection();
      if (sel && !sel.isCollapsed && this.blockForSelection()) {
        e.preventDefault();
        this.openLinkDialog(null);
      }
    }
  },

  onPaste(e) {
    const sel = getSelection();
    if (!sel || sel.isCollapsed || !this.blockForSelection()) return;
    const text = (e.clipboardData || window.clipboardData).getData("text").trim();
    if (!/^https?:\/\//.test(text)) return;
    e.preventDefault();
    this.savedRange = sel.getRangeAt(0).cloneRange();
    this.makeLink(text);
  },

  // wrap the saved selection in a link
  makeLink(href) {
    const range = this.savedRange;
    if (!range) return;
    const a = document.createElement("a");
    a.href = href;
    a.dataset.target = "link";
    try {
      range.surroundContents(a);
    } catch {
      a.appendChild(range.extractContents());
      range.insertNode(a);
    }
  },

  wrapSelection(tag) {
    const range = this.savedRange;
    if (!range) return;
    const el = document.createElement(tag);
    try {
      range.surroundContents(el);
    } catch {
      el.appendChild(range.extractContents());
      range.insertNode(el);
    }
  },

  openLinkDialog(href) {
    this.closeDialog();
    const sel = getSelection();
    if (!sel.isCollapsed) this.savedRange = sel.getRangeAt(0).cloneRange();
    const dialog = document.createElement("div");
    dialog.className = "dialog";
    dialog.setAttribute("role", "dialog");
    dialog.dataset.dialog = "link";
    dialog.innerHTML =
      '<label class="dialog-label">Link address' +
      '<input type="text" value="" /></label>' +
      '<div class="dialog-buttons"><button data-cancel>Cancel</button><button data-save>Save</button></div>';
    const input = dialog.querySelector("input");
    input.value = href || "";
    const save = () => {
      const url = input.value.trim();
      if (url && this.editingLink) this.editingLink.href = url;
      else if (url) this.makeLink(url);
      this.closeDialog();
    };
    dialog.querySelector("[data-save]").addEventListener("click", save);
    dialog.querySelector("[data-cancel]").addEventListener("click", () => this.closeDialog());
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") save();
      if (e.key === "Escape") this.closeDialog();
    });
    document.getElementById("overlay-layer").appendChild(dialog);
    input.focus();
    input.select();
  },

  closeDialog() {
    this.editingLink = null;
    for (const el of document.querySelectorAll('[data-dialog="link"]')) el.remove();
  },

  // ---- tiny highlighter, colors from tokens only ----
  highlight(text, lang) {
    const kws = KEYWORDS[lang] || [];
    const comment = lang === "bash" || lang === "yaml" ? "#" : "//";
    const re = new RegExp(
      `(${comment.charAt(0)}[^\\n]*)|("(?:[^"\\\\]|\\\\.)*"|'(?:[^'\\\\]|\\\\.)*')|([A-Za-z_]\\w*)`,
      "g",
    );
    let out = "";
    let last = 0;
    let m;
    while ((m = re.exec(text))) {
      out += proto.esc(text.slice(last, m.index));
      if (m[1]) out += `<span class="tok-cm">${proto.esc(m[1])}</span>`;
      else if (m[2]) out += `<span class="tok-str">${proto.esc(m[2])}</span>`;
      else if (kws.includes(m[3])) out += `<span class="tok-kw">${proto.esc(m[3])}</span>`;
      else out += proto.esc(m[3]);
      last = re.lastIndex;
    }
    return out + proto.esc(text.slice(last));
  },

  registerActions() {
    proto.onAction("bold", "block", () => this.wrapSelection("strong"));
    proto.onAction("italic", "block", () => this.wrapSelection("em"));
    proto.onAction("strike", "block", () => this.wrapSelection("s"));
    proto.onAction("code", "block", () => this.wrapSelection("code"));
    proto.onAction("link", "block", () => this.openLinkDialog(null));
    proto.onAction("turn-into", "block", (t) => {
      const r = this.toolbar.getBoundingClientRect();
      proto.menu.open("turn-into", "turn-into", t, r.left, r.bottom + 4);
    });
    proto.onAction("edit-link", "link", (a) => {
      this.editingLink = a;
      this.openLinkDialog(a.href);
    });
    proto.onAction("remove-link", "link", (a) => {
      a.replaceWith(...a.childNodes);
    });
    proto.onAction("remove-image", "image", (img) => {
      proto.blocks.deleteBlocks(img.closest("[data-block]"));
    });
  },
};

document.addEventListener("DOMContentLoaded", () => proto.inline.init());