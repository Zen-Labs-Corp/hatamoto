# ADR 0023: Branches are long-lived edit changesets

Status: accepted (owner may revise)

Issue: [#667](https://github.com/Zen-Labs-Corp/hatamoto/issues/667).

Extends: [ADR 0004](0004-plugin-changesets.md) (plugin changesets).

Related: [ADR 0011](0011-review-policy.md) (review policy), [ADR 0013](0013-authorization-interface.md) (authorization interface), [ADR 0022](0022-entity-history-per-row.md) (entity history).

## Context

People want to prepare many changes on a copy of the site, look them over and put them live together. Core already has most of the parts. A changeset holds a set of items, each with the base token of the live object it was made against. It can be published, reverted and previewed, and a second change to the same object is detected by comparing tokens.

## Decision

1. A branch is a changeset with `kind = 'edit'` and no expiry, linked from a row in `hatamoto_branches`. There is no new changeset kind and no new origin string. Rows that are merged later keep the origin owner.
2. A branch holds one item per changed object and replaces it in place on every save. The item keeps the `BaseToken` of the live object at the first edit. An item version, `branch_rev`, goes up on each save, and a writer who saves with an older version gets a conflict.
3. The choice of branch is stored in the server-side session (`hatamoto_sessions.branch_id`). Every request checks it again: the branch must still be open and the user must still hold the permission.
4. A new permission, `branch.use`, covers listing, creating and switching branches. Editors and owners have it. Every save is also checked per kind, in the same way as a save on live.
5. Version 1 puts entries, terms, menus, redirects and media alt text on a branch. Everything else stays live-only: content types, plugins, users, themes, forms, webhooks, comments, scheduled publishing, term assignments and media captions. A route that is not on the allow-list answers "Switch to Live to change this."
6. A branch save never writes to live tables, live caches or the usage index. The preview source and the branch source are `contentsource` sources that lay the branch items over live data, so branch data does not reach a live cache.
7. A site has at most 20 open branches.

## Why

Review, plugins and branches then share one path for publishing, reverting and conflicts. Each of those paths has been tested against real data, and a second one for branches would have to be kept in step with it.

A copy of the database was the other option. It costs storage in proportion to the site, it drifts from live the day after it is made, it carries secrets into a second place, and uploaded files would be duplicated or shared between two sets of rows. Items against a base token avoid all four.

A new changeset kind was ruled out because the existing kinds drive the review screens and the sweeper, and a kind they do not know would be skipped or mishandled. The review queries tell a branch apart by its presence in `hatamoto_branches`, so an older reader sees an ordinary edit and a newer one can leave it out.

## When to revisit

1. Switching the theme on a branch.
2. Term assignments on a branch.
3. Media captions, credits and folders on a branch.
4. Merging only some of the items of a branch.
5. API and MCP access to branches.
6. Rolling back to an older binary while branches are open. [UPGRADES](../UPGRADES.md) describes the steps for now.
