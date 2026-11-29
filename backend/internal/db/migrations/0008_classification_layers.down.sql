-- Destructive downgrade: revision history, empty overrides, public cache and review flags are lost.
-- Current effective categories remain, public provenance becomes manual for the old binary.
DROP TRIGGER initialize_library_classification ON libraries;
DROP TRIGGER assign_library_package ON libraries;
DROP FUNCTION initialize_library_classification();
DROP FUNCTION assign_library_package();
DROP FUNCTION project_library_classification(uuid, boolean);
DROP VIEW effective_library_classifications;
DROP TABLE classification_revision_categories;
DROP TABLE classification_restorations;
DROP TABLE classification_revisions;
ALTER TABLE strategic_marks DROP COLUMN requires_review;
ALTER TABLE library_categories DROP CONSTRAINT library_categories_source_check;
UPDATE library_categories SET source = 'manual' WHERE source = 'public';
ALTER TABLE library_categories ADD CONSTRAINT library_categories_source_check CHECK (source IN ('manual', 'github', 'llm'));
ALTER TABLE categories DROP COLUMN taxonomy_key;
ALTER TABLE libraries DROP COLUMN package_id;
DROP TABLE packages;
DROP FUNCTION classification_package_key(text);
DROP FUNCTION classification_unescape(text);
