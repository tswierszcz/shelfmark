-- Expand-only migration: current library IDs, memberships and strategic marks stay intact.
-- Decode only purl path components (a plus sign is literal, never a space).
CREATE FUNCTION classification_unescape(value text) RETURNS text
LANGUAGE plpgsql IMMUTABLE STRICT AS $$
DECLARE result bytea := ''::bytea; pos integer := 1; ch text;
BEGIN
    WHILE pos <= length(value) LOOP
        ch := substr(value, pos, 1);
        IF ch = '%' THEN
            IF substr(value, pos + 1, 2) !~ '^[0-9a-fA-F]{2}$' THEN RAISE EXCEPTION 'Invalid purl escape'; END IF;
            result := result || decode(substr(value, pos + 1, 2), 'hex');
            pos := pos + 3;
        ELSE
            result := result || convert_to(ch, 'UTF8');
            pos := pos + 1;
        END IF;
    END LOOP;
    RETURN convert_from(result, 'UTF8');
END $$;

CREATE FUNCTION classification_package_key(purl text) RETURNS text
LANGUAGE plpgsql IMMUTABLE STRICT AS $$
DECLARE path text; ecosystem text; namespace text; artifact text;
BEGIN
    IF lower(left(purl, 4)) <> 'pkg:' THEN RAISE EXCEPTION 'Invalid package URL'; END IF;
    path := ltrim(substr(purl, 5), '/');
    IF strpos(path, '/') = 0 THEN RAISE EXCEPTION 'Invalid package URL'; END IF;
    ecosystem := lower(split_part(path, '/', 1));
    path := substr(path, strpos(path, '/') + 1);
    path := split_part(split_part(path, '#', 1), '?', 1);
    -- Version is the last raw @; escaped @ remains part of a coordinate.
    path := regexp_replace(path, '@[^@]*$', '');
    artifact := classification_unescape(regexp_replace(path, '^.*/', ''));
    namespace := CASE WHEN strpos(path, '/') > 0
        THEN classification_unescape(trim(both '/' from regexp_replace(path, '/[^/]*$', ''))) ELSE '' END;
    IF artifact = '' THEN RAISE EXCEPTION 'Package name is required'; END IF;
    -- Length separators are unnecessary for Maven: neither coordinate contains ':'.
    IF ecosystem = 'maven' AND (namespace = '' OR namespace ~ '[:/]' OR artifact ~ '[:/]') THEN
        RAISE EXCEPTION 'Invalid Maven coordinates';
    END IF;
    RETURN ecosystem || ':' || namespace || ':' || artifact;
END $$;

CREATE TABLE packages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    package_key text NOT NULL UNIQUE
);
ALTER TABLE libraries ADD COLUMN package_id uuid REFERENCES packages(id);
INSERT INTO packages(package_key) SELECT DISTINCT classification_package_key(purl) FROM libraries;
UPDATE libraries SET package_id = p.id FROM packages p WHERE p.package_key = classification_package_key(libraries.purl);
ALTER TABLE libraries ALTER COLUMN package_id SET NOT NULL;
CREATE INDEX libraries_package_id_idx ON libraries(package_id);

ALTER TABLE categories ADD COLUMN taxonomy_key text NOT NULL DEFAULT ('local:' || gen_random_uuid()::text);
-- Explicit mapping; other, locally-created categories retain their local namespace.
UPDATE categories SET taxonomy_key = mapping.key FROM (VALUES
    ('logging', 'public:logging'), ('http-client', 'public:http-client'),
    ('serialization', 'public:serialization'), ('orm-persistence', 'public:orm-persistence'),
    ('dependency-injection', 'public:dependency-injection'), ('testing', 'public:testing'),
    ('build-tooling', 'public:build-tooling'), ('security-crypto', 'public:security-crypto'),
    ('messaging', 'public:messaging'), ('metrics-observability', 'public:metrics-observability'),
    ('web-framework', 'public:web-framework'), ('utility', 'public:utility'),
    ('json-processing', 'public:json-processing'), ('validation', 'public:validation')
) AS mapping(name, key) WHERE categories.name = mapping.name;
ALTER TABLE categories ADD CONSTRAINT categories_taxonomy_key_key UNIQUE (taxonomy_key);

CREATE TABLE classification_revisions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    package_id uuid NOT NULL REFERENCES packages(id),
    library_id uuid REFERENCES libraries(id) ON DELETE CASCADE,
    origin text NOT NULL CHECK (origin IN ('local', 'legacy', 'public')),
    state text NOT NULL CHECK (state IN ('reviewed', 'automated', 'withdrawn')),
    active boolean NOT NULL DEFAULT true,
    author text NOT NULL,
    reason text NOT NULL,
    release_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (origin <> 'public' OR (library_id IS NULL AND release_id IS NOT NULL)),
    CHECK (origin <> 'legacy' OR library_id IS NOT NULL)
);
CREATE UNIQUE INDEX classification_library_head ON classification_revisions(library_id)
    WHERE active AND library_id IS NOT NULL;
CREATE UNIQUE INDEX classification_package_head ON classification_revisions(package_id, origin)
    WHERE active AND library_id IS NULL;
CREATE TABLE classification_restorations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    package_id uuid NOT NULL REFERENCES packages(id),
    library_id uuid REFERENCES libraries(id) ON DELETE CASCADE,
    author text NOT NULL,
    reason text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE classification_revision_categories (
    revision_id uuid NOT NULL REFERENCES classification_revisions(id) ON DELETE CASCADE,
    category_id uuid NOT NULL REFERENCES categories(id),
    source text NOT NULL CHECK (source IN ('manual', 'github', 'llm', 'public')),
    PRIMARY KEY (revision_id, category_id)
);
ALTER TABLE library_categories DROP CONSTRAINT library_categories_source_check;
ALTER TABLE library_categories ADD CONSTRAINT library_categories_source_check CHECK (source IN ('manual', 'github', 'llm', 'public'));
ALTER TABLE strategic_marks ADD COLUMN requires_review boolean NOT NULL DEFAULT false;

-- Keep mixed manual/github/llm provenance on each attachment; never publish legacy data.
INSERT INTO classification_revisions(package_id, library_id, origin, state, author, reason)
SELECT l.package_id, l.id, 'legacy',
    CASE WHEN bool_and(lc.source = 'manual') THEN 'reviewed' ELSE 'automated' END,
    'migration:0008', 'Preserved pre-catalog classification'
FROM libraries l JOIN library_categories lc ON lc.library_id = l.id GROUP BY l.id;
INSERT INTO classification_revision_categories(revision_id, category_id, source)
SELECT r.id, lc.category_id, lc.source FROM classification_revisions r
JOIN library_categories lc ON lc.library_id = r.library_id;

CREATE VIEW effective_library_classifications AS
SELECT l.id AS library_id, chosen.id AS revision_id, chosen.origin, chosen.state,
       chosen.library_id AS scope_library_id, chosen.author, chosen.reason, chosen.release_id
FROM libraries l
LEFT JOIN LATERAL (
    SELECT r.* FROM classification_revisions r
    WHERE r.active AND r.package_id = l.package_id
      AND (r.library_id = l.id OR r.library_id IS NULL)
    ORDER BY CASE WHEN r.library_id = l.id THEN 0 WHEN r.origin = 'local' THEN 1 ELSE 2 END
    LIMIT 1
) chosen ON true;

-- All projection writers share this transaction lock, including insertion of a new version.
CREATE FUNCTION project_library_classification(target uuid, settle_unknown boolean DEFAULT true) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE chosen effective_library_classifications%ROWTYPE;
BEGIN
    PERFORM pg_advisory_xact_lock(734002, 8);
    SELECT * INTO STRICT chosen FROM effective_library_classifications WHERE library_id = target;
    UPDATE strategic_marks sm SET requires_review = true
    WHERE sm.library_id = target AND sm.active
      AND EXISTS (SELECT 1 FROM library_categories old WHERE old.library_id = target AND old.category_id = sm.category_id)
      AND NOT EXISTS (SELECT 1 FROM classification_revision_categories rc
          WHERE rc.revision_id = chosen.revision_id AND chosen.state <> 'withdrawn' AND rc.category_id = sm.category_id);
    DELETE FROM library_categories WHERE library_id = target;
    INSERT INTO library_categories(library_id, category_id, source)
    SELECT target, category_id, source FROM classification_revision_categories
    WHERE revision_id = chosen.revision_id AND chosen.state <> 'withdrawn';
    IF chosen.revision_id IS NOT NULL OR settle_unknown THEN
        UPDATE libraries SET status = CASE WHEN chosen.revision_id IS NOT NULL AND chosen.state <> 'withdrawn'
            THEN 'categorized' ELSE 'needs_manual' END, error_detail = NULL, updated_at = now() WHERE id = target;
    END IF;
END $$;

CREATE FUNCTION assign_library_package() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(734002, 8);
    INSERT INTO packages(package_key) VALUES (classification_package_key(NEW.purl))
        ON CONFLICT (package_key) DO UPDATE SET package_key = EXCLUDED.package_key RETURNING id INTO NEW.package_id;
    RETURN NEW;
END $$;
CREATE TRIGGER assign_library_package BEFORE INSERT ON libraries FOR EACH ROW EXECUTE FUNCTION assign_library_package();
CREATE FUNCTION initialize_library_classification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM project_library_classification(NEW.id, false);
    RETURN NEW;
END $$;
CREATE TRIGGER initialize_library_classification AFTER INSERT ON libraries FOR EACH ROW EXECUTE FUNCTION initialize_library_classification();
