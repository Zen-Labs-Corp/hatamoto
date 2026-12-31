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

## Amendment: merge (2026-12-30)

Merge, review and undo are now part of branches. The decisions:

1. A merge publishes every item of the branch through one all-or-nothing call of the changeset engine, in one transaction, and marks the branch merged in the same transaction. It refuses while any item conflicts with live. The existing publish, revert and review paths keep their behaviour.
2. A new permission, `branch.merge`, belongs to the Owner and covers merging and undoing. Merge, the last approval and undo also run the caller's save check on every item inside the transaction, so a person never applies through a branch what they could not save directly. Keep branch on a deleted entry needs the delete permission.
3. A branch has a fourth status, `in_review`. Review sends the whole branch as one request, and only entry items need reviewers. The final approval merges, with the approver as the actor and the requester in the audit detail. A change to live after the request blocks the approval. The branch flow does not reuse the single-change publish for review or withdrawal.
4. A merge can be undone once, within 30 days, by reverting the changeset. A change made on live after the merge is kept and reported. A merged branch is never reopened.
5. Discard deletes the items and ends the preview links. The branch row and its audit entries stay. Merged and discarded branches are read-only.
6. The history schema gets no reason column. The label "Merged branch <name>" lives in the `branch.merge` audit detail, and the history of each entry names the merging person.
7. A merge or undo that touches anything but entries clears the rendered pages and queues a purge of every page, because those changes reach pages that no entry event names.

The items in "When to revisit" stay open, except that merging is no longer one of them. Merging some of the items of a branch, scheduled merges, and API and MCP merge remain out of scope.

## Amendment: restore from history (2026-12-31)

An owner can put an object back to an earlier state from History. The decisions:

1. Menus, terms, redirects, site settings and theme settings restore through an edit changeset. The restore is visible as a changeset and can be reverted like any other.
2. Content types restore their field definitions directly, and media files restore their alt text, caption and credit directly (never the folder, which moves the file between the private and public stores). Each runs in one locked transaction that is stamped with the acting user. They do not use a changeset, because section 5 keeps content types live-only and the media changeset kind covers alt text only.
3. Menus changed by search and replace can now be restored from History.
