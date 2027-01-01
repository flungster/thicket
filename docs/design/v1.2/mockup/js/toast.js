// Toasts: bottom right, 10 seconds, optional Undo (spec §7).
window.proto = window.proto || {};

proto.toast = {
  show(message, undoFn) {
    const layer = document.getElementById("toast-layer");
    const el = document.createElement("div");
    el.className = "toast";
    el.dataset.toast = "";

    const span = document.createElement("span");
    span.textContent = message;
    el.appendChild(span);

    if (undoFn) {
      const btn = document.createElement("button");
      btn.className = "toast-undo";
      btn.dataset.action = "undo";
      btn.textContent = "Undo";
      btn.addEventListener("click", () => {
        undoFn();
        el.remove();
      });
      el.appendChild(btn);
    }

    layer.appendChild(el);
    while (layer.children.length > 3) layer.firstChild.remove();
    setTimeout(() => el.remove(), 10000);
  },
};