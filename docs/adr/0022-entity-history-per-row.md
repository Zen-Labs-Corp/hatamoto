# ADR 0022: Entity history stays a row-level trigger

Status: accepted (owner may revise)

Issue: [#1118](https://github.com/Zen-Labs-Corp/hatamoto/issues/1118).

## Context

Every change to an entity that alters its snapshot writes a history row. The
UPDATE trigger on `hatamoto_entities` (`trg_history_upd_entities`, last set in
migration `202612261600`) runs once per updated row. For each row it calls
`hatamoto_history_record`, which locks the entity's open history row, closes it
and inserts the new one, so three indexes and a jsonb snapshot are written per
entity. A single statement that touches many entities (publishing a batch,
a locale conversion rewriting slugs, an import, a person backfill) pays that
cost once per row.

The issue asked for two things before any change: a benchmark of bulk updates
with the current trigger, and a decision on whether a per-statement trigger,
with its changed semantics, is acceptable.

## Measurements

`BenchmarkBulkEntityUpdate` in `backend/migrations` runs one
`UPDATE hatamoto_entities SET sort_order = sort_order + 1` over n published
entities of one schema, with the trigger on and then disabled. Each statement
changes a snapshot column, so every row writes history.

```
DATABASE_URL=... go test -tags integration -run '^$' -bench BulkEntityUpdate ./migrations/
```

Postgres 16 on one desktop machine (6-core Ryzen 5 5600, fsync off, local
socket), 20 statements per case, statistics fresh (`ANALYZE` before each case):

| Rows per statement | Trigger on, per statement | Trigger off, per statement | Added per row |
|---|---|---|---|
| 1 | 0.9 ms | 0.6 ms | 0.3 ms |
| 1,000 | 0.32 s | 0.042 s | 0.28 ms |
| 10,000 | 3.7 s | 0.41 s | 0.33 ms |

The history write costs about eight times the update itself and grows
linearly with the row count. A run without the `ANALYZE` step showed the
1,000-row case at 1.8 to 2.1 s: right after many history rows are written, the
recorder's lookups can run on stale statistics until autovacuum analyzes the
table.

## Decision

1. The entity UPDATE trigger stays row-level. History keeps one row per entity
   state, written by `hatamoto_history_record`, as today.
2. The benchmark stays in the tree so the next change to the history path can
   be measured against these numbers.

## Why

A statement-level trigger with a transition table could still write one row
per entity, but the work per entity (lock the open row, close it, insert the
new one, update three indexes, build the snapshot) stays the same unless the
recorder is rewritten as one set-based statement. That rewrite would replace
the same-transaction collapse and the no-op check that the time-travel readers
rely on, and the two guard tests that read the trigger definition
(`TestHistoryEntityTriggerListsEveryColumn`, `TestHistoryTriggerCostDownUp`)
could not stay as they are. The bulk writers in core touch at most a few
thousand rows per statement, which at these numbers costs one to a few
seconds, in background jobs and one-off operations rather than page requests.

## When to revisit

A bulk path that updates tens of thousands of entities in one statement on
a request path, or a set-based recorder prototype that cuts the 1,000-row case
by 30% or more while `TestHistoryEntityUpdateWhen` and
`TestHistoryEntityAndThemeTriggers` pass unchanged.
