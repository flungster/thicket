-- migrate:up

-- R2-F20: rename propagation rewrites the link text of pages the user never
-- edited and must not move them in "newest first" lists. The auto-bump stays
-- the default; a transaction-local opt-out keeps the row's timestamp when the
-- GUC thicket.preserve_updated_at is 'on'.

CREATE OR REPLACE FUNCTION public.set_updated_at() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  IF coalesce(current_setting('thicket.preserve_updated_at', true), 'off') = 'on' THEN
    RETURN NEW;
  END IF;
  NEW.updated_at = now();
  RETURN NEW;
END $$;

-- migrate:down

CREATE OR REPLACE FUNCTION public.set_updated_at() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END $$;