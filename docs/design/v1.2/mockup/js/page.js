// The page screen: title, tags, then blocks (spec §5).
window.proto = window.proto || {};

proto.page = {
  render() {
    const screen = document.querySelector('[data-screen="page"]');
    if (screen.dataset.rendered) return;
    const d = proto.data;

    const title = document.createElement("h1");
    title.className = "page-title";
    title.textContent = d.pageTitle;
    screen.appendChild(title);

    const tags = document.createElement("div");
    tags.className = "tag-row";
    for (const t of d.pageTags) {
      const chip = document.createElement("span");
      chip.className = "tag";
      chip.textContent = t;
      tags.appendChild(chip);
    }
    screen.appendChild(tags);

    const props = document.createElement("div");
    props.className = "properties";
    props.dataset.region = "properties";
    props.hidden = !d.hasProperties;
    for (const p of d.pageProperties) {
      const rowEl = document.createElement("div");
      rowEl.className = "prop-row";
      rowEl.innerHTML = `<span class="prop-label">${proto.esc(p.label)}</span><span>${proto.esc(p.value)}</span>`;
      props.appendChild(rowEl);
    }
    screen.appendChild(props);

    const blocks = document.createElement("div");
    blocks.className = "blocks";
    screen.appendChild(blocks);
    proto.blocks.init(blocks, d.pageBlocks);

    screen.dataset.rendered = "1";
  },
};

document.addEventListener("DOMContentLoaded", () => proto.page.render());