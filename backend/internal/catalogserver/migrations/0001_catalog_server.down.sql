-- Destroys only the independent Catalog Server's data, not organization tables.
DROP TABLE catalog_tokens;
DROP TABLE catalog_installations;
DROP TABLE catalog_published_releases;
DROP FUNCTION catalog_release_immutable();
DROP TABLE catalog_heads;
DROP TABLE catalog_reviews;
DROP TABLE catalog_proposals;
DROP TABLE catalog_taxonomy;
