-- Fix two seed descriptions that contradict the collections spec (R6-F03):
-- URL properties have no label, and boards can group by more than select properties.

-- migrate:up
UPDATE ref_property_type SET description = 'Link' WHERE key = 'URL';
UPDATE ref_view_type SET description = 'Board grouped by a property' WHERE key = 'BOARD';

-- migrate:down
UPDATE ref_property_type SET description = 'Link with optional label' WHERE key = 'URL';
UPDATE ref_view_type SET description = 'Board grouped by a select property' WHERE key = 'BOARD';
