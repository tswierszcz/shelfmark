CREATE TABLE user_deletions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL,
    email text NOT NULL,
    role text NOT NULL,
    actor_id uuid NOT NULL,
    actor_email text NOT NULL,
    google_history jsonb NOT NULL,
    deleted_at timestamptz NOT NULL DEFAULT now()
);
