-- Branch merge, review and undo (#667). Adds nullable columns and widens the status check with
-- 'in_review'. Widening the check and the new partial unique index are contract changes for the
-- schema linter; no release up to v1.5 reads or writes hatamoto_branches, and the previous binary
-- writes only 'open', 'merged' and 'discarded', which the wider check accepts. The old open-name
-- index stays, so a rolled-back binary still reports a name clash. Rollback floor: unchanged.

-- hatamoto:contract unused-since v1.5

-- +goose Up
ALTER TABLE public.hatamoto_branches
  ADD COLUMN IF NOT EXISTS merged_by uuid NULL,
  ADD COLUMN IF NOT EXISTS undone_at timestamptz NULL,
  ADD COLUMN IF NOT EXISTS review_requested_by uuid NULL,
  ADD COLUMN IF NOT EXISTS review_requested_at timestamptz NULL,
  ADD COLUMN IF NOT EXISTS review_note text NULL;
ALTER TABLE public.hatamoto_branches DROP CONSTRAINT IF EXISTS hatamoto_branches_status_check;
ALTER TABLE public.hatamoto_branches ADD CONSTRAINT hatamoto_branches_status_check
  CHECK (status IN ('open','in_review','merged','discarded'));
CREATE UNIQUE INDEX IF NOT EXISTS hatamoto_branches_active_name
  ON public.hatamoto_branches (lower(name)) WHERE status IN ('open','in_review');

-- +goose Down
UPDATE public.hatamoto_branches SET status = 'open' WHERE status = 'in_review';
DROP INDEX IF EXISTS public.hatamoto_branches_active_name;
ALTER TABLE public.hatamoto_branches DROP CONSTRAINT IF EXISTS hatamoto_branches_status_check;
ALTER TABLE public.hatamoto_branches ADD CONSTRAINT hatamoto_branches_status_check CHECK (status IN ('open','merged','discarded'));
ALTER TABLE public.hatamoto_branches DROP COLUMN IF EXISTS review_note, DROP COLUMN IF EXISTS review_requested_at,
  DROP COLUMN IF EXISTS review_requested_by, DROP COLUMN IF EXISTS undone_at, DROP COLUMN IF EXISTS merged_by;
