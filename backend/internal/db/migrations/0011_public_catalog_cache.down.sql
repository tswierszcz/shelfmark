-- Effective classifications remain, including their release IDs, but download
-- history, staged bytes and activation audit are lost. Disable catalog sync first.
DROP TABLE public_catalog_activations;
DROP TABLE public_catalog_state;
DROP TABLE public_catalog_releases;
