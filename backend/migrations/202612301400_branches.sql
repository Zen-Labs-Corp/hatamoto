-- +goose Up
-- Branches (#667): a named, long-lived edit changeset. Expand-only: the previous binary
-- ignores the table and the new nullable columns (see docs/UPGRADES.md "Branches and rollback").
-- hatamoto_sessions.branch_id carries no foreign key (an inline REFERENCES on an existing table is a
-- contract change); branch rows are never deleted by the app, and a dangling id reads as no branch.
CREATE TABLE IF NOT EXISTS public.hatamoto_branches (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name         text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
  owner_id     uuid NULL REFERENCES public.hatamoto_users(id) ON DELETE SET NULL,
  status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open','merged','discarded')),
  changeset_id bigint NULL REFERENCES public.hatamoto_changesets(id) ON DELETE SET NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  merged_at    timestamptz NULL,
  discarded_at timestamptz NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS hatamoto_branches_open_name ON public.hatamoto_branches (lower(name)) WHERE status = 'open';
CREATE UNIQUE INDEX IF NOT EXISTS hatamoto_branches_changeset ON public.hatamoto_branches (changeset_id) WHERE changeset_id IS NOT NULL;
ALTER TABLE public.hatamoto_sessions ADD COLUMN IF NOT EXISTS branch_id uuid NULL;
ALTER TABLE public.hatamoto_changeset_items
  ADD COLUMN IF NOT EXISTS branch_rev integer NULL,
  ADD COLUMN IF NOT EXISTS saved_by uuid NULL,
  ADD COLUMN IF NOT EXISTS saved_at timestamptz NULL;

-- +goose Down
ALTER TABLE public.hatamoto_changeset_items DROP COLUMN IF EXISTS saved_at, DROP COLUMN IF EXISTS saved_by, DROP COLUMN IF EXISTS branch_rev;
ALTER TABLE public.hatamoto_sessions DROP COLUMN IF EXISTS branch_id;
DROP TABLE IF EXISTS public.hatamoto_branches;
