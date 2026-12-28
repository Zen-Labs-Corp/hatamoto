# ADR 0022: Entity history stays a row-level trigger

Status: accepted (owner may revise)

Issue: [#1118](https://github.com/Zen-Labs-Corp/hatamoto/issues/1118).

## Context

Every change to an entity that alters its snapshot writes a history row. The
UPDATE trigger on `hatamoto_entities` (`trg_history_upd_entities`, last set in
migration `202612261600`) runs once per updated row. For each row it calls
`hatamoto_history_record`, which locks the entity's open history row, closes it
and inserts the new one, so a jsonb snapshot and an entry in each index on
`hatamoto_history` are written per entity. That table has seven indexes (the
primary key, `_object_idx`, `_open_idx`, `_closed_idx`, `_from_idx`,
`_entity_slug_idx`, `_entity_id_idx`) and an eighth, the `pg_trgm` GIN index
`_snapshot_trgm_idx` on the snapshot text, which exists only where the
extension could be installed. A single statement that touches many entities (publishing a batch,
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
DATABASE_URL=... go test -tags integration -run '^$' -bench BulkEntityUpdate -benchtime 20x -timeout 30m ./migrations/
```

Postgres 16 on one desktop machine (6-core Ryzen 5 5600, fsync off, local
socket), 20 statements per case, statistics fresh (`ANALYZE` before each case):

| Rows per statement | Trigger on, per statement | Trigger off, per statement | Added per row |
|---|---|---|---|
| 1 | 0.9 ms | 0.6 ms | 0.3 ms |
| 1,000 | 0.32 s | 0.042 s | 0.28 ms |
| 10,000 | 3.7 s | 0.41 s | 0.33 ms |

The history write costs about 6 to 8 times the update itself at 1,000 to
10,000 rows and grows linearly with the row count. These numbers are the warm
case. A run without the `ANALYZE` step showed the 1,000-row case at 1.8 to
2.1 s, five to six times slower. A fresh or upgraded install, whose history
table has never been analyzed, gets these cold numbers on its first bulk
operation. The likely cause is stale planner statistics for the recorder's
lookups, but no query plan was captured, so that is not confirmed. The
measured runs may or may not have had the `pg_trgm` index; its share of the
cost was not measured, so expect different per-row numbers without it.

## Decision

1. The entity UPDATE trigger stays row-level. History keeps one row per entity
   state, written by `hatamoto_history_record`, as today.
2. The benchmark stays in the tree so the next change to the history path can
   be measured against these numbers.

## Why

A statement-level trigger with a transition table could still write one row
per entity, but the work per entity (lock the open row, close it, insert the
new one, update the indexes, build the snapshot) stays the same unless the
recorder is rewritten as one set-based statement. That rewrite would replace
the same-transaction collapse and the no-op check that the time-travel readers
rely on, and the two guard tests that read the trigger definition
(`TestHistoryEntityTriggerListsEveryColumn`, `TestHistoryTriggerCostDownUp`)
could not stay as they are. Most bulk writers in core (imports, backfills, batch publishing) run in
background jobs and one-off operations, where seconds are harmless.

The exception is locale conversion. The admin POST handler calls
`LocaleConvert.Apply` (`settings_locale_convert.go`), which runs set-based
UPDATEs over every entity the plan touches (locales, slugs, parents, strips)
in one transaction, inside the request. That is the known request-path
exposure. The default `SERVER_WRITE_TIMEOUT` is 30 s. At the measured 0.33
ms per row, 30 s covers about 90,000 history writes across all statements of
one conversion; at the cold-statistics rate (five to six times slower) it
covers about 15,000 to 18,000. A site with a few tens of thousands of entities
and a plan that rewrites both locale and slug can therefore exceed the
timeout. The transaction still commits, but the browser sees a dropped
connection. This ADR keeps the per-row decision anyway, for the reasons above,
and records the exposure instead of hiding it.

## When to revisit

1. Locale conversion on a large site: a report of a timed-out conversion, or
   a decision to support sites above roughly 15,000 entities. Then prototype
   a set-based recorder, or move the conversion off the request.
2. A bulk path that updates tens of thousands of entities in one statement on
   a request path.
3. A set-based recorder prototype that cuts the 1,000-row case by 30% or more
   while `TestHistoryEntityUpdateWhen` and `TestHistoryEntityAndThemeTriggers`
   pass unchanged.
