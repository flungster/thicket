-- sanitize.lua — the sidecar's pandoc filter (R7-F03, decision 2): only
-- images named by a plain file name may reach the renderer; every other
-- Image (paths, URLs, data URIs) becomes its alt text, and raw inlines and
-- blocks are dropped. Percent-encoding is decoded before the check, so
-- %2F and friends do not hide a separator.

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

function Image(img)
  if plainFile(img.src or "") then
    return nil -- keep: a file staged with the request
  end
  local alt = img.alt or ""
  if alt == "" then
    return pandoc.Inlines{} -- unsafe with no text: drop it entirely
  end
  return pandoc.Inlines{pandoc.Str(alt)} -- unsafe: the alt text stands in
end

-- Raw content never reaches Typst or Pandoc's image loader.
function RawInline() return pandoc.Inlines{} end

function RawBlock() return {} end
