-- sanitize.lua — the sidecar's pandoc filter (R7-F03, decision 2). Pandoc's
-- Typst writer escapes text, but copies some of what the document controls
-- into the Typst source as code. This filter removes all of it:
--
--   * attributes: `typst:*` keys become raw Typst arguments, so every element
--     that can carry attributes loses them. Two things survive, both checked
--     against a strict pattern: a code language and a heading identifier.
--   * raw inlines and blocks, and document metadata (template variables).
--   * citations, which become #cite calls: the text the author typed stays.
--   * images not named by a plain file name (paths, URLs, data URIs) become
--     their alt text. Percent-encoding is decoded before the check, so %2F
--     and friends do not hide a separator.

local function decode(src)
  return (src:gsub("%%(%x%x)", function(hex)
    local byte = tonumber(hex, 16)
    if not byte then return "%" end
    return string.char(byte)
  end))
end

-- plainFile reports whether src is exactly one file name: not empty, not a
-- dot or double-dot (after decoding), and holding no path separator.
local function plainFile(src)
  if src == "" or src == "." or src == ".." then
    return false
  end
  local decoded = decode(src)
  if decoded == "." or decoded == ".." then
    return false
  end
  for _, sep in ipairs({ "/", "\\", ":" }) do
    if decoded:find(sep, 1, true) then
      return false
    end
  end
  return true
end

local function image(img)
  if not plainFile(img.src or "") then
    return img.caption -- unsafe: the alt text stands in
  end
  img.attr = pandoc.Attr()
  return img -- a file staged with the request
end

-- stripAttr removes every attribute from an element that carries them.
local function stripAttr(el)
  el.attr = pandoc.Attr()
  return el
end

-- keepLanguage strips a code element down to its language: the first class,
-- and only when it is a plain name.
local function keepLanguage(el)
  local lang = el.classes[1] or ""
  if lang:find("^[%w_+-]+$") then
    el.attr = pandoc.Attr("", { lang })
  else
    el.attr = pandoc.Attr()
  end
  return el
end

local function stripRows(rows)
  for _, row in ipairs(rows) do
    row.attr = pandoc.Attr()
    for _, cell in ipairs(row.cells) do
      cell.attr = pandoc.Attr()
    end
  end
end

-- A table carries attributes on itself and on each of its parts.
local function stripTable(tbl)
  tbl.attr = pandoc.Attr()
  tbl.head.attr = pandoc.Attr()
  stripRows(tbl.head.rows)
  for _, body in ipairs(tbl.bodies) do
    body.attr = pandoc.Attr()
    stripRows(body.head)
    stripRows(body.body)
  end
  tbl.foot.attr = pandoc.Attr()
  stripRows(tbl.foot.rows)
  return tbl
end

-- headingIDs holds the identifiers kept on headings, the only link targets
-- left in the document.
local headingIDs = {}

-- header keeps the identifier when it is a plain name (letters of any script,
-- digits, "_", "-", ".") that no earlier heading uses: Typst refuses to link
-- to a label that occurs twice.
local function header(el)
  local id = el.identifier
  if id:find("^[%w_.\128-\255-]+$") and not headingIDs[id] then
    headingIDs[id] = true
    el.attr = pandoc.Attr(id)
  else
    el.attr = pandoc.Attr()
  end
  return el
end

-- link drops a link to an anchor that no longer exists, keeping its text:
-- Typst refuses to build a document with a dangling label.
local function link(el)
  if el.target:sub(1, 1) == "#" and not headingIDs[el.target:sub(2)] then
    return el.content
  end
  return stripAttr(el)
end

-- Two passes: every heading must be known before the first link is checked.
return {
  { Header = header },
  {
    Meta = function() return pandoc.Meta({}) end,
    RawInline = function() return pandoc.Inlines({}) end,
    RawBlock = function() return pandoc.Blocks({}) end,
    Cite = function(el) return el.content end,
    Image = image,
    Link = link,
    Span = stripAttr,
    Div = stripAttr,
    Figure = stripAttr,
    Table = stripTable,
    Code = keepLanguage,
    CodeBlock = keepLanguage,
  },
}
