--
-- PostgreSQL database dump
--


-- Dumped from database version 18.7 (Debian 18.7-1.pgdg13+5)
-- Dumped by pg_dump version 18.7 (Debian 18.7-1.pgdg13+5)

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: citext; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public;


--
-- Name: EXTENSION citext; Type: COMMENT; Schema: -; Owner: 
--

COMMENT ON EXTENSION citext IS 'data type for case-insensitive character strings';


--
-- Name: pg_trgm; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;


--
-- Name: EXTENSION pg_trgm; Type: COMMENT; Schema: -; Owner: 
--

COMMENT ON EXTENSION pg_trgm IS 'text similarity measurement and index searching based on trigrams';


--
-- Name: unaccent; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;


--
-- Name: EXTENSION unaccent; Type: COMMENT; Schema: -; Owner: 
--

COMMENT ON EXTENSION unaccent IS 'text search dictionary that removes accents';


--
-- Name: html_escape(text); Type: FUNCTION; Schema: public; Owner: thicket
--

CREATE FUNCTION public.html_escape(t text) RETURNS text
    LANGUAGE sql IMMUTABLE
    AS $$
  SELECT replace(replace(replace(replace(replace(
    t, '&', '&amp;'),
    '<', '&lt;'),
    '>', '&gt;'),
    '"', '&quot;'),
    '''', '&#39;')
$$;


ALTER FUNCTION public.html_escape(t text) OWNER TO thicket;

--
-- Name: set_updated_at(); Type: FUNCTION; Schema: public; Owner: thicket
--

CREATE FUNCTION public.set_updated_at() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  IF coalesce(current_setting('thicket.preserve_updated_at', true), 'off') = 'on' THEN
    RETURN NEW;
  END IF;
  NEW.updated_at = now();
  RETURN NEW;
END $$;


ALTER FUNCTION public.set_updated_at() OWNER TO thicket;

--
-- Name: thicket_search; Type: TEXT SEARCH CONFIGURATION; Schema: public; Owner: thicket
--

CREATE TEXT SEARCH CONFIGURATION public.thicket_search (
    PARSER = pg_catalog."default" );

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR asciiword WITH public.unaccent, english_stem;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR word WITH public.unaccent, english_stem;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR numword WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR email WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR url WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR host WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR sfloat WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR version WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR hword_numpart WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR hword_part WITH public.unaccent, english_stem;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR hword_asciipart WITH public.unaccent, english_stem;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR numhword WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR asciihword WITH public.unaccent, english_stem;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR hword WITH public.unaccent, english_stem;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR url_path WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR file WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR "float" WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR "int" WITH simple;

ALTER TEXT SEARCH CONFIGURATION public.thicket_search
    ADD MAPPING FOR uint WITH simple;


ALTER TEXT SEARCH CONFIGURATION public.thicket_search OWNER TO thicket;

SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: attachments; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.attachments (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    page_id uuid,
    sha256 bytea NOT NULL,
    mime_type text NOT NULL,
    size_bytes bigint NOT NULL,
    filename text NOT NULL,
    storage_key text NOT NULL,
    created_by uuid,
    CONSTRAINT attachments_filename_check CHECK (((char_length(filename) >= 1) AND (char_length(filename) <= 255))),
    CONSTRAINT attachments_size_bytes_check CHECK ((size_bytes >= 0))
);


ALTER TABLE public.attachments OWNER TO thicket;

--
-- Name: collection_schemas; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.collection_schemas (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    page_id uuid NOT NULL,
    schema jsonb DEFAULT '{"properties": []}'::jsonb NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    created_by uuid,
    updated_by uuid
);


ALTER TABLE public.collection_schemas OWNER TO thicket;

--
-- Name: collection_views; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.collection_views (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    collection_page_id uuid NOT NULL,
    name text NOT NULL,
    view_type_key text NOT NULL,
    "position" text NOT NULL COLLATE pg_catalog."C",
    definition jsonb DEFAULT '{}'::jsonb NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    created_by uuid,
    updated_by uuid,
    CONSTRAINT collection_views_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 100)))
);


ALTER TABLE public.collection_views OWNER TO thicket;

--
-- Name: favorites; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.favorites (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    user_id uuid NOT NULL,
    page_id uuid NOT NULL,
    "position" text NOT NULL COLLATE pg_catalog."C"
);


ALTER TABLE public.favorites OWNER TO thicket;

--
-- Name: invites; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.invites (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    token_hash bytea NOT NULL,
    role_key text DEFAULT 'MEMBER'::text NOT NULL,
    email public.citext,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone,
    used_by uuid,
    created_by uuid NOT NULL
);


ALTER TABLE public.invites OWNER TO thicket;

--
-- Name: jobs; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.jobs (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    job_kind_key text NOT NULL,
    job_status_key text DEFAULT 'QUEUED'::text NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    run_at timestamp with time zone DEFAULT now() NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    attempts integer DEFAULT 0 NOT NULL,
    max_attempts integer DEFAULT 5 NOT NULL,
    last_error text,
    locked_by text,
    result jsonb,
    created_by uuid
);


ALTER TABLE public.jobs OWNER TO thicket;

--
-- Name: page_links; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.page_links (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    source_page_id uuid NOT NULL,
    target_page_id uuid,
    target_title text NOT NULL,
    link_kind_key text NOT NULL
);


ALTER TABLE public.page_links OWNER TO thicket;

--
-- Name: page_revisions; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.page_revisions (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    page_id uuid NOT NULL,
    page_version integer NOT NULL,
    title text NOT NULL,
    frontmatter_raw text NOT NULL,
    content_md text NOT NULL,
    author_id uuid
);


ALTER TABLE public.page_revisions OWNER TO thicket;

--
-- Name: page_tags; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.page_tags (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    page_id uuid NOT NULL,
    tag_id uuid NOT NULL
);


ALTER TABLE public.page_tags OWNER TO thicket;

--
-- Name: page_views; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.page_views (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    user_id uuid NOT NULL,
    page_id uuid NOT NULL,
    viewed_at timestamp with time zone DEFAULT now() NOT NULL
);


ALTER TABLE public.page_views OWNER TO thicket;

--
-- Name: pages; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.pages (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    space_id uuid NOT NULL,
    parent_id uuid,
    "position" text NOT NULL COLLATE pg_catalog."C",
    title text DEFAULT ''::text NOT NULL,
    icon text,
    frontmatter_raw text DEFAULT ''::text NOT NULL,
    properties jsonb DEFAULT '{}'::jsonb NOT NULL,
    content_md text DEFAULT ''::text NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    search tsvector GENERATED ALWAYS AS ((setweight(to_tsvector('public.thicket_search'::regconfig, COALESCE(title, ''::text)), 'A'::"char") || setweight(to_tsvector('public.thicket_search'::regconfig, COALESCE(content_md, ''::text)), 'B'::"char"))) STORED,
    created_by uuid,
    updated_by uuid,
    is_collection boolean DEFAULT false NOT NULL,
    CONSTRAINT pages_icon_check CHECK ((char_length(icon) <= 32)),
    CONSTRAINT pages_not_own_parent_chk CHECK (((parent_id IS NULL) OR (parent_id <> id))),
    CONSTRAINT pages_title_check CHECK ((char_length(title) <= 500))
);


ALTER TABLE public.pages OWNER TO thicket;

--
-- Name: ref_export_format; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_export_format (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_export_format_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_export_format OWNER TO thicket;

--
-- Name: ref_export_scope; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_export_scope (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_export_scope_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_export_scope OWNER TO thicket;

--
-- Name: ref_filter_operator; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_filter_operator (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_filter_operator_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_filter_operator OWNER TO thicket;

--
-- Name: ref_import_source; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_import_source (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_import_source_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_import_source OWNER TO thicket;

--
-- Name: ref_job_kind; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_job_kind (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_job_kind_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_job_kind OWNER TO thicket;

--
-- Name: ref_job_status; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_job_status (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_job_status_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_job_status OWNER TO thicket;

--
-- Name: ref_link_kind; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_link_kind (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_link_kind_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_link_kind OWNER TO thicket;

--
-- Name: ref_option_color; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_option_color (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_option_color_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_option_color OWNER TO thicket;

--
-- Name: ref_property_type; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_property_type (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_property_type_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_property_type OWNER TO thicket;

--
-- Name: ref_signup_mode; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_signup_mode (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_signup_mode_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_signup_mode OWNER TO thicket;

--
-- Name: ref_sort_direction; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_sort_direction (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_sort_direction_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_sort_direction OWNER TO thicket;

--
-- Name: ref_space_role; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_space_role (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_space_role_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_space_role OWNER TO thicket;

--
-- Name: ref_space_visibility; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_space_visibility (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_space_visibility_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_space_visibility OWNER TO thicket;

--
-- Name: ref_user_role; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_user_role (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_user_role_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_user_role OWNER TO thicket;

--
-- Name: ref_view_type; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.ref_view_type (
    key text NOT NULL,
    description text NOT NULL,
    CONSTRAINT ref_view_type_key_chk CHECK ((key ~ '^[A-Z][A-Z0-9_]*$'::text))
);


ALTER TABLE public.ref_view_type OWNER TO thicket;

--
-- Name: schema_migrations; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.schema_migrations (
    version character varying NOT NULL
);


ALTER TABLE public.schema_migrations OWNER TO thicket;

--
-- Name: sessions; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.sessions (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    user_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    user_agent text,
    ip inet
);


ALTER TABLE public.sessions OWNER TO thicket;

--
-- Name: settings; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.settings (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    key text NOT NULL,
    value jsonb NOT NULL,
    updated_by uuid,
    CONSTRAINT settings_key_check CHECK ((key ~ '^[a-z][a-z0-9_.]*$'::text))
);


ALTER TABLE public.settings OWNER TO thicket;

--
-- Name: shares; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.shares (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    token text NOT NULL,
    page_id uuid NOT NULL,
    password_hash text,
    expires_at timestamp with time zone,
    created_by uuid NOT NULL,
    updated_by uuid
);


ALTER TABLE public.shares OWNER TO thicket;

--
-- Name: space_members; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.space_members (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    space_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role_key text NOT NULL
);


ALTER TABLE public.space_members OWNER TO thicket;

--
-- Name: spaces; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.spaces (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    slug public.citext NOT NULL,
    name text NOT NULL,
    description text,
    icon text,
    visibility_key text DEFAULT 'PRIVATE'::text NOT NULL,
    created_by uuid,
    updated_by uuid,
    CONSTRAINT spaces_description_check CHECK ((char_length(description) <= 1000)),
    CONSTRAINT spaces_icon_check CHECK ((char_length(icon) <= 32)),
    CONSTRAINT spaces_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 100))),
    CONSTRAINT spaces_slug_check CHECK ((slug OPERATOR(public.~) '^[a-z0-9][a-z0-9-]{0,62}$'::public.citext))
);


ALTER TABLE public.spaces OWNER TO thicket;

--
-- Name: tags; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.tags (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    name public.citext NOT NULL,
    CONSTRAINT tags_name_check CHECK ((name OPERATOR(public.~) '^[^\s#,]{1,64}$'::public.citext))
);


ALTER TABLE public.tags OWNER TO thicket;

--
-- Name: users; Type: TABLE; Schema: public; Owner: thicket
--

CREATE TABLE public.users (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    email public.citext NOT NULL,
    username public.citext NOT NULL,
    display_name text NOT NULL,
    password_hash text,
    role_key text DEFAULT 'MEMBER'::text NOT NULL,
    disabled_at timestamp with time zone,
    last_login_at timestamp with time zone,
    CONSTRAINT users_display_name_check CHECK (((char_length(display_name) >= 1) AND (char_length(display_name) <= 100))),
    CONSTRAINT users_email_check CHECK ((char_length((email)::text) <= 320)),
    CONSTRAINT users_username_check CHECK ((username OPERATOR(public.~) '^[a-zA-Z0-9_.-]{2,40}$'::public.citext))
);


ALTER TABLE public.users OWNER TO thicket;

--
-- Name: attachments attachments_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.attachments
    ADD CONSTRAINT attachments_pkey PRIMARY KEY (id);


--
-- Name: collection_schemas collection_schemas_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_schemas
    ADD CONSTRAINT collection_schemas_pkey PRIMARY KEY (id);


--
-- Name: collection_views collection_views_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_views
    ADD CONSTRAINT collection_views_pkey PRIMARY KEY (id);


--
-- Name: favorites favorites_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.favorites
    ADD CONSTRAINT favorites_pkey PRIMARY KEY (id);


--
-- Name: invites invites_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_pkey PRIMARY KEY (id);


--
-- Name: jobs jobs_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_pkey PRIMARY KEY (id);


--
-- Name: page_links page_links_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_links
    ADD CONSTRAINT page_links_pkey PRIMARY KEY (id);


--
-- Name: page_revisions page_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_revisions
    ADD CONSTRAINT page_revisions_pkey PRIMARY KEY (id);


--
-- Name: page_tags page_tags_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_tags
    ADD CONSTRAINT page_tags_pkey PRIMARY KEY (id);


--
-- Name: page_views page_views_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_views
    ADD CONSTRAINT page_views_pkey PRIMARY KEY (id);


--
-- Name: pages pages_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.pages
    ADD CONSTRAINT pages_pkey PRIMARY KEY (id);


--
-- Name: ref_export_format ref_export_format_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_export_format
    ADD CONSTRAINT ref_export_format_pkey PRIMARY KEY (key);


--
-- Name: ref_export_scope ref_export_scope_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_export_scope
    ADD CONSTRAINT ref_export_scope_pkey PRIMARY KEY (key);


--
-- Name: ref_filter_operator ref_filter_operator_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_filter_operator
    ADD CONSTRAINT ref_filter_operator_pkey PRIMARY KEY (key);


--
-- Name: ref_import_source ref_import_source_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_import_source
    ADD CONSTRAINT ref_import_source_pkey PRIMARY KEY (key);


--
-- Name: ref_job_kind ref_job_kind_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_job_kind
    ADD CONSTRAINT ref_job_kind_pkey PRIMARY KEY (key);


--
-- Name: ref_job_status ref_job_status_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_job_status
    ADD CONSTRAINT ref_job_status_pkey PRIMARY KEY (key);


--
-- Name: ref_link_kind ref_link_kind_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_link_kind
    ADD CONSTRAINT ref_link_kind_pkey PRIMARY KEY (key);


--
-- Name: ref_option_color ref_option_color_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_option_color
    ADD CONSTRAINT ref_option_color_pkey PRIMARY KEY (key);


--
-- Name: ref_property_type ref_property_type_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_property_type
    ADD CONSTRAINT ref_property_type_pkey PRIMARY KEY (key);


--
-- Name: ref_signup_mode ref_signup_mode_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_signup_mode
    ADD CONSTRAINT ref_signup_mode_pkey PRIMARY KEY (key);


--
-- Name: ref_sort_direction ref_sort_direction_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_sort_direction
    ADD CONSTRAINT ref_sort_direction_pkey PRIMARY KEY (key);


--
-- Name: ref_space_role ref_space_role_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_space_role
    ADD CONSTRAINT ref_space_role_pkey PRIMARY KEY (key);


--
-- Name: ref_space_visibility ref_space_visibility_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_space_visibility
    ADD CONSTRAINT ref_space_visibility_pkey PRIMARY KEY (key);


--
-- Name: ref_user_role ref_user_role_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_user_role
    ADD CONSTRAINT ref_user_role_pkey PRIMARY KEY (key);


--
-- Name: ref_view_type ref_view_type_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.ref_view_type
    ADD CONSTRAINT ref_view_type_pkey PRIMARY KEY (key);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: sessions sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);


--
-- Name: settings settings_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.settings
    ADD CONSTRAINT settings_pkey PRIMARY KEY (id);


--
-- Name: shares shares_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.shares
    ADD CONSTRAINT shares_pkey PRIMARY KEY (id);


--
-- Name: space_members space_members_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.space_members
    ADD CONSTRAINT space_members_pkey PRIMARY KEY (id);


--
-- Name: spaces spaces_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.spaces
    ADD CONSTRAINT spaces_pkey PRIMARY KEY (id);


--
-- Name: tags tags_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.tags
    ADD CONSTRAINT tags_pkey PRIMARY KEY (id);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: attachments_page_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX attachments_page_idx ON public.attachments USING btree (page_id) WHERE (deleted_at IS NULL);


--
-- Name: attachments_sha256_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX attachments_sha256_idx ON public.attachments USING btree (sha256);


--
-- Name: collection_schemas_page_id_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX collection_schemas_page_id_live_uq ON public.collection_schemas USING btree (page_id) WHERE (deleted_at IS NULL);


--
-- Name: collection_views_page_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX collection_views_page_idx ON public.collection_views USING btree (collection_page_id, "position") WHERE (deleted_at IS NULL);


--
-- Name: favorites_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX favorites_live_uq ON public.favorites USING btree (user_id, page_id) WHERE (deleted_at IS NULL);


--
-- Name: invites_token_hash_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX invites_token_hash_live_uq ON public.invites USING btree (token_hash) WHERE (deleted_at IS NULL);


--
-- Name: jobs_claim_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX jobs_claim_idx ON public.jobs USING btree (job_status_key, run_at) WHERE (deleted_at IS NULL);


--
-- Name: page_links_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX page_links_live_uq ON public.page_links USING btree (source_page_id, link_kind_key, target_page_id, target_title) NULLS NOT DISTINCT WHERE (deleted_at IS NULL);


--
-- Name: page_links_target_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX page_links_target_idx ON public.page_links USING btree (target_page_id) WHERE (deleted_at IS NULL);


--
-- Name: page_links_unresolved_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX page_links_unresolved_idx ON public.page_links USING btree (lower(target_title)) WHERE ((deleted_at IS NULL) AND (target_page_id IS NULL));


--
-- Name: page_revisions_page_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX page_revisions_page_idx ON public.page_revisions USING btree (page_id, created_at DESC) WHERE (deleted_at IS NULL);


--
-- Name: page_tags_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX page_tags_live_uq ON public.page_tags USING btree (page_id, tag_id) WHERE (deleted_at IS NULL);


--
-- Name: page_tags_tag_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX page_tags_tag_idx ON public.page_tags USING btree (tag_id) WHERE (deleted_at IS NULL);


--
-- Name: page_views_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX page_views_live_uq ON public.page_views USING btree (user_id, page_id) WHERE (deleted_at IS NULL);


--
-- Name: page_views_recent_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX page_views_recent_idx ON public.page_views USING btree (user_id, viewed_at DESC) WHERE (deleted_at IS NULL);


--
-- Name: pages_parent_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX pages_parent_idx ON public.pages USING btree (parent_id) WHERE (deleted_at IS NULL);


--
-- Name: pages_properties_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX pages_properties_idx ON public.pages USING gin (properties jsonb_path_ops);


--
-- Name: pages_search_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX pages_search_idx ON public.pages USING gin (search);


--
-- Name: pages_sibling_position_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX pages_sibling_position_live_uq ON public.pages USING btree (space_id, parent_id, "position") NULLS NOT DISTINCT WHERE (deleted_at IS NULL);


--
-- Name: pages_title_trgm_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX pages_title_trgm_idx ON public.pages USING gin (title public.gin_trgm_ops);


--
-- Name: pages_updated_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX pages_updated_idx ON public.pages USING btree (space_id, updated_at DESC) WHERE (deleted_at IS NULL);


--
-- Name: sessions_token_hash_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX sessions_token_hash_live_uq ON public.sessions USING btree (token_hash) WHERE (deleted_at IS NULL);


--
-- Name: sessions_user_idx; Type: INDEX; Schema: public; Owner: thicket
--

CREATE INDEX sessions_user_idx ON public.sessions USING btree (user_id) WHERE (deleted_at IS NULL);


--
-- Name: settings_key_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX settings_key_live_uq ON public.settings USING btree (key) WHERE (deleted_at IS NULL);


--
-- Name: shares_page_id_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX shares_page_id_live_uq ON public.shares USING btree (page_id) WHERE (deleted_at IS NULL);


--
-- Name: shares_token_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX shares_token_live_uq ON public.shares USING btree (token) WHERE (deleted_at IS NULL);


--
-- Name: space_members_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX space_members_live_uq ON public.space_members USING btree (space_id, user_id) WHERE (deleted_at IS NULL);


--
-- Name: spaces_slug_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX spaces_slug_live_uq ON public.spaces USING btree (slug) WHERE (deleted_at IS NULL);


--
-- Name: tags_name_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX tags_name_live_uq ON public.tags USING btree (name) WHERE (deleted_at IS NULL);


--
-- Name: users_email_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX users_email_live_uq ON public.users USING btree (email) WHERE (deleted_at IS NULL);


--
-- Name: users_username_live_uq; Type: INDEX; Schema: public; Owner: thicket
--

CREATE UNIQUE INDEX users_username_live_uq ON public.users USING btree (username) WHERE (deleted_at IS NULL);


--
-- Name: attachments attachments_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER attachments_set_updated_at BEFORE UPDATE ON public.attachments FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: collection_schemas collection_schemas_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER collection_schemas_set_updated_at BEFORE UPDATE ON public.collection_schemas FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: collection_views collection_views_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER collection_views_set_updated_at BEFORE UPDATE ON public.collection_views FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: favorites favorites_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER favorites_set_updated_at BEFORE UPDATE ON public.favorites FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: invites invites_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER invites_set_updated_at BEFORE UPDATE ON public.invites FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: jobs jobs_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER jobs_set_updated_at BEFORE UPDATE ON public.jobs FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: page_links page_links_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER page_links_set_updated_at BEFORE UPDATE ON public.page_links FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: page_revisions page_revisions_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER page_revisions_set_updated_at BEFORE UPDATE ON public.page_revisions FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: page_tags page_tags_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER page_tags_set_updated_at BEFORE UPDATE ON public.page_tags FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: page_views page_views_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER page_views_set_updated_at BEFORE UPDATE ON public.page_views FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: pages pages_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER pages_set_updated_at BEFORE UPDATE ON public.pages FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: sessions sessions_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER sessions_set_updated_at BEFORE UPDATE ON public.sessions FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: settings settings_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER settings_set_updated_at BEFORE UPDATE ON public.settings FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: shares shares_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER shares_set_updated_at BEFORE UPDATE ON public.shares FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: space_members space_members_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER space_members_set_updated_at BEFORE UPDATE ON public.space_members FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: spaces spaces_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER spaces_set_updated_at BEFORE UPDATE ON public.spaces FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: tags tags_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER tags_set_updated_at BEFORE UPDATE ON public.tags FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: users users_set_updated_at; Type: TRIGGER; Schema: public; Owner: thicket
--

CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON public.users FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: attachments attachments_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.attachments
    ADD CONSTRAINT attachments_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: attachments attachments_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.attachments
    ADD CONSTRAINT attachments_page_id_fkey FOREIGN KEY (page_id) REFERENCES public.pages(id);


--
-- Name: collection_schemas collection_schemas_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_schemas
    ADD CONSTRAINT collection_schemas_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: collection_schemas collection_schemas_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_schemas
    ADD CONSTRAINT collection_schemas_page_id_fkey FOREIGN KEY (page_id) REFERENCES public.pages(id);


--
-- Name: collection_schemas collection_schemas_updated_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_schemas
    ADD CONSTRAINT collection_schemas_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id);


--
-- Name: collection_views collection_views_collection_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_views
    ADD CONSTRAINT collection_views_collection_page_id_fkey FOREIGN KEY (collection_page_id) REFERENCES public.pages(id);


--
-- Name: collection_views collection_views_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_views
    ADD CONSTRAINT collection_views_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: collection_views collection_views_updated_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_views
    ADD CONSTRAINT collection_views_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id);


--
-- Name: collection_views collection_views_view_type_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.collection_views
    ADD CONSTRAINT collection_views_view_type_key_fkey FOREIGN KEY (view_type_key) REFERENCES public.ref_view_type(key);


--
-- Name: favorites favorites_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.favorites
    ADD CONSTRAINT favorites_page_id_fkey FOREIGN KEY (page_id) REFERENCES public.pages(id);


--
-- Name: favorites favorites_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.favorites
    ADD CONSTRAINT favorites_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);


--
-- Name: invites invites_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: invites invites_role_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_role_key_fkey FOREIGN KEY (role_key) REFERENCES public.ref_user_role(key);


--
-- Name: invites invites_used_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_used_by_fkey FOREIGN KEY (used_by) REFERENCES public.users(id);


--
-- Name: jobs jobs_created_by_fk; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_created_by_fk FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: jobs jobs_job_kind_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_job_kind_key_fkey FOREIGN KEY (job_kind_key) REFERENCES public.ref_job_kind(key);


--
-- Name: jobs jobs_job_status_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_job_status_key_fkey FOREIGN KEY (job_status_key) REFERENCES public.ref_job_status(key);


--
-- Name: page_links page_links_link_kind_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_links
    ADD CONSTRAINT page_links_link_kind_key_fkey FOREIGN KEY (link_kind_key) REFERENCES public.ref_link_kind(key);


--
-- Name: page_links page_links_source_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_links
    ADD CONSTRAINT page_links_source_page_id_fkey FOREIGN KEY (source_page_id) REFERENCES public.pages(id);


--
-- Name: page_links page_links_target_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_links
    ADD CONSTRAINT page_links_target_page_id_fkey FOREIGN KEY (target_page_id) REFERENCES public.pages(id);


--
-- Name: page_revisions page_revisions_author_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_revisions
    ADD CONSTRAINT page_revisions_author_id_fkey FOREIGN KEY (author_id) REFERENCES public.users(id);


--
-- Name: page_revisions page_revisions_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_revisions
    ADD CONSTRAINT page_revisions_page_id_fkey FOREIGN KEY (page_id) REFERENCES public.pages(id);


--
-- Name: page_tags page_tags_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_tags
    ADD CONSTRAINT page_tags_page_id_fkey FOREIGN KEY (page_id) REFERENCES public.pages(id);


--
-- Name: page_tags page_tags_tag_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_tags
    ADD CONSTRAINT page_tags_tag_id_fkey FOREIGN KEY (tag_id) REFERENCES public.tags(id);


--
-- Name: page_views page_views_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_views
    ADD CONSTRAINT page_views_page_id_fkey FOREIGN KEY (page_id) REFERENCES public.pages(id);


--
-- Name: page_views page_views_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.page_views
    ADD CONSTRAINT page_views_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);


--
-- Name: pages pages_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.pages
    ADD CONSTRAINT pages_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: pages pages_parent_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.pages
    ADD CONSTRAINT pages_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES public.pages(id);


--
-- Name: pages pages_space_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.pages
    ADD CONSTRAINT pages_space_id_fkey FOREIGN KEY (space_id) REFERENCES public.spaces(id);


--
-- Name: pages pages_updated_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.pages
    ADD CONSTRAINT pages_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id);


--
-- Name: sessions sessions_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);


--
-- Name: settings settings_updated_by_fk; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.settings
    ADD CONSTRAINT settings_updated_by_fk FOREIGN KEY (updated_by) REFERENCES public.users(id);


--
-- Name: shares shares_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.shares
    ADD CONSTRAINT shares_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: shares shares_page_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.shares
    ADD CONSTRAINT shares_page_id_fkey FOREIGN KEY (page_id) REFERENCES public.pages(id);


--
-- Name: shares shares_updated_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.shares
    ADD CONSTRAINT shares_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id);


--
-- Name: space_members space_members_role_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.space_members
    ADD CONSTRAINT space_members_role_key_fkey FOREIGN KEY (role_key) REFERENCES public.ref_space_role(key);


--
-- Name: space_members space_members_space_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.space_members
    ADD CONSTRAINT space_members_space_id_fkey FOREIGN KEY (space_id) REFERENCES public.spaces(id);


--
-- Name: space_members space_members_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.space_members
    ADD CONSTRAINT space_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);


--
-- Name: spaces spaces_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.spaces
    ADD CONSTRAINT spaces_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id);


--
-- Name: spaces spaces_updated_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.spaces
    ADD CONSTRAINT spaces_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id);


--
-- Name: spaces spaces_visibility_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.spaces
    ADD CONSTRAINT spaces_visibility_key_fkey FOREIGN KEY (visibility_key) REFERENCES public.ref_space_visibility(key);


--
-- Name: users users_role_key_fkey; Type: FK CONSTRAINT; Schema: public; Owner: thicket
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_role_key_fkey FOREIGN KEY (role_key) REFERENCES public.ref_user_role(key);


--
-- PostgreSQL database dump complete
--


