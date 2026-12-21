-- HTML escaping for search snippets: ts_headline runs over escaped text so
-- the snippet contains only <mark> markup (architecture.md §8, API§2.6).

-- migrate:up
CREATE FUNCTION html_escape(t text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT replace(replace(replace(replace(replace(
    t, '&', '&amp;'),
    '<', '&lt;'),
    '>', '&gt;'),
    '"', '&quot;'),
    '''', '&#39;')
$$;

-- migrate:down
DROP FUNCTION IF EXISTS html_escape(text);