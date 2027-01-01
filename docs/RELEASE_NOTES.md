# Release notes

## Next release: translated fact usage and malformed fact spans

- **What.** Editing a translated fact entry now purges pages that embed any member of its translation group. The entry's **Used in** list and usage counts include those references too, including JSON-LD reference paths. An unclosed fact span no longer removes content after the enclosing element.
- **Compatibility.** No API change. Usage lookups conservatively include all members of the target's translation group, regardless of locale or publication status.
- **Migration.** None; existing reference rows work without rebuilding the index. **Rollback floor:** unchanged.

## Next release: branches: merge into live, review, undo and discard

- **What.** **Merge into live** puts every change of a branch on the live site in one step, all or nothing, once no change clashes with live. When review is on for an entry in the branch, **Send for review** sends the whole branch as one request, an approval at the last stage merges it, and a change made on live after the request blocks the approval until the branch is sent back and settled. Reviewers find requests on the Branches list. **Undo merge** works for 30 days: the merged changes come off the live site, and changes made on live since stay and are reported. **Discard branch** deletes the changes, ends the preview links and keeps the audit record. Merged and discarded branches are read-only and hidden in the list unless **Show merged and discarded** is ticked. A merge that changes anything but entries clears the page cache and purges the CDN.
- **Compatibility.** A new permission, `branch.merge`, for the Owner. Merging, approving and undoing need the permission that saves each change in the branch, so a branch with site or theme settings needs an Owner, and Keep branch on a deleted page now also needs the permission to delete it. A reviewer who is not an Owner cannot approve a branch that holds settings. Nobody who owns a branch or saved a change in it can approve it. Preview links and View site pause while a branch is in review and work again when it is open. New audit actions: `branch.merge`, `branch.undo`, `branch.discard`, `branch.review_request`, `branch.review_send_back` and `branch.review_withdraw`. No API or MCP access.
- **Migration.** Nullable columns on `hatamoto_branches` (`merged_by`, `undone_at`, `review_requested_by`, `review_requested_at`, `review_note`), a status check that also allows `in_review`, and a partial unique index on the name of an active branch. **Rollback floor:** unchanged; see UPGRADES "Branches and rollback", whose statements now also cover branches in review.

## Next release: branches show where they clash with the live site

- **What.** The Branch page groups what a branch changes (Pages, Menus, Terms, Redirects, Media, Theme settings, Site settings) and shows a **Live (now)** and a **Branch** column for each change, plus "This change also changes N pages." When someone changed the same thing on Live, a badge says so ("Changed on live since", "Deleted on live", "URL taken on live" or "Content type changed on live"). **Keep branch** makes the branch values replace the live ones, **Take live** drops the branch change, and **Edit** opens the editor on the branch with a **Live (now)** card. The Branches list has a **Conflicts** column.
- **Compatibility.** Keep branch and Take live need the permission that saves that kind of object. Two new audit actions, `branch.conflict_keep` and `branch.conflict_take_live`. No API or MCP access.
- **Migration.** Two nullable columns on `hatamoto_changeset_items` (expand-only), the content type fingerprint and the time an item was first based on live (`schema_fp`, `based_at`). Nothing else is stored about a clash. **Rollback floor:** unchanged; the older binary ignores the columns.

## Next release: branches: prepare changes away from the live site

- **What.** Create a branch, switch to it in the top bar, and save entries, terms, menus, redirects and media alt text to it while the site stays unchanged. A strip shows which branch you are on, entries carry a **Save to branch** button, lists mark what the branch changes, and a Branches list and a Branch page show every branch and what it holds. **View site** in the branch strip opens the site with the branch applied (2 hours, with a bar and **Exit branch view**), and **Share preview link** on the Branch page shares it with people who have no account (1, 7 or 30 days, optional password, listed under **Preview sites**, ended by a revoke, the expiry or a merge or discard). The sitemap, feeds, `robots.txt`, `llms.txt`, static export and IndexNow stay live. Not yet: conflicts between branches.
- **What.** An owner can also save the site title, tagline, logo and favicon, the brand and theme colours, fonts and corner sizes, the theme strings and the active theme's own settings to a branch. Each field is its own change, a changed field is marked and shows the live value, and **Reset** puts one back to live. The branch view does not show these, or media alt text, yet. The rest of Settings, and switching themes, stay on Live.
- **Compatibility.** A new permission, `branch.use`, for Editor and Owner. There is no API or MCP access. Sites on static hosting must regenerate their web server config so it passes the new `hm_branch` cookie to Hatamoto. Saving settings on a branch needs an Owner, so an Editor on a branch still cannot open those screens.
- **Migration.** A new table, `hatamoto_branches`, a nullable `hatamoto_sessions.branch_id`, and nullable `branch_rev`, `saved_by` and `saved_at` on `hatamoto_changeset_items` (expand-only). Settings on a branch are stored as items of two new kinds, `site_settings` and `theme_settings`; the kind column is plain text, so there is no schema change. **Rollback floor:** unchanged; see UPGRADES "Branches and rollback".

## Next release: form fields tell the browser what they are, and the confirmation takes focus

- **What.** A form field has an **Autofill** box (Advanced) that sets its `autocomplete` words, so browsers can fill in a name, email, phone or address. An empty box keeps the usual choice: email and phone fields get `email` and `tel`, and a text field named exactly `name`, `full_name`, `first_name`, `last_name`, `company`, `address`, `city`, `postcode` or `country` (and a few like them) gets the matching word. Other fields get none. `off` switches it off for one field. Card, password and one-time-code words are refused. The form widget, the contact form section and the embed snippet print the attribute.
- **What.** After a send, focus moves to the confirmation message, both when the page updates in place and when the server shows `?submitted=1` after a plain post, so keyboard and screen reader users land on it. Themes that build their own form markup get `.Autocomplete` on each field and can copy the message markup (see Themes).
- **What.** A kit form field can carry `autocomplete` when the kit lists the new feature `forms.autocomplete` in `requires`.
- **Compatibility.** Forms without an explicit setting gain only the inferred attribute. A plain post that ends on a form's success page was already fixed in 1.5.11; a regression test now covers it.
- **Migration.** None. **Rollback floor:** unchanged; the older binary ignores the stored `autocomplete` key.

## Next release: clients can pin comments on a preview site

- **What.** A preview site has an **Allow comments** switch (on by default) in the share dialog. With it on, the bar shows a **Comment** button. A visitor presses it, clicks a spot on the page, types a name (email is optional) and a comment, and the comment appears there as a numbered pin. Everyone with the link sees the pins' names and text, never the email. Under a past-date view the button is hidden.
- **What.** **Preview sites** has a **Comments** action per site. The page lists each pin with its page, text, author and time, in an Open and a Resolved tab. **Open at pin** opens the page in the preview with the pin focused. **Resolve** and **Reopen** are audit-logged. Owners and editors can use them.
- **What.** The creator of the preview site gets one mail per hour at most: the first new pin sends at once, and pins that arrive within the hour go out together in the next hourly run (job `preview_pin_digest`). Pins are deleted with the preview site. A site holds up to 200 open pins.
- **Compatibility.** Existing preview sites get comments on. Pin posts use the spam checks and the `/preview/` rate limit, plus a limit of 5 posts per address with a refill of one every 5 seconds. A page served with a sandboxing Content Security Policy by a community script cannot load the pin layer. Sites on static hosting need no new rule: the pin routes sit under `/-/`.
- **Migration.** A new table `hatamoto_preview_pins` and three columns on `hatamoto_preview_sites` (expand only). **Rollback floor:** unchanged; an older release ignores the new table and columns.

## Next release: share a preview of the whole site, drafts included

- **What.** Owners and editors can share a link to the whole site from the top bar (**Share a preview site**). The link works for 1, 7 or 30 days and can have a password. Drafts are included by default. Visitors browse the live site plus draft and scheduled entries, with a bar that says "Preview of" and the end date, and an **Exit preview** link. Preview pages are never cached or indexed, and forms and sign-in are switched off. **Preview sites** lists every active link with its opens and a **Revoke** button. A link that has ended says "This preview has ended" (410).
- **Compatibility.** New permission `preview_site.manage` (Owner and Editor). Sites on static hosting must regenerate their web server config so it passes the new `hm_preview` cookie to Hatamoto. Draft links for a single entry work as before.
- **Migration.** A new table `hatamoto_preview_sites`. **Rollback floor:** unchanged (the change only adds).

## Next release: facts from one entry in text and the builder

- **What.** A rich-text toolbar has **Insert fact**: pick an entry, then one of its fields, such as the Friday hours of a "Business hours" entry. The page stores the entry and the field, never the value, and shows the current value, so one edit updates every page.
- **What.** A new **Fact** block in the page builder shows one field of an entry as "label: value", with a text, number or date format.
- **What.** A fact shows the value in the language of the page, then in the default language. In a past-date view it shows the value of that date.
- **What.** In structured data, `x-schema-org-from` on a property that points at another entry prints a value from that entry, such as a venue's address as an event's location. It goes one reference deep and applies to the JSON-LD of the page.
- **What.** The **Used in** card and the CDN purge now include pages that embed a fact of the entry. A fact inside a reusable block does not purge the pages that use the block.
- **Compatibility.** An older binary shows nothing where a fact is: its sanitiser drops the span attributes, and it does not know the `fact` block. If you roll back to an older release, saving a page that has facts there removes them for good, and they do not come back when you upgrade again. Do not edit such pages on the older release.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: see where an entry is used before you save it

- **What.** An entry that other pages use now has a **Used in** card in the editor. It lists the pages, menus and theme settings that point at it, with drafts marked. Saving an entry that live pages show asks for confirmation and names the pages. Deleting or unpublishing it warns with the same list.
- **What.** Saving an entry purges at the CDN the published pages that use it, and everything when a menu or a theme setting uses it. A `refs` value whose entry no longer exists renders nothing and logs one warning, `render: refs: missing entry`.
- **What.** `hatamoto refs rebuild` and a daily job (`entry_refs_rebuild`) rebuild the index.
- **Compatibility.** The card and the confirmation appear in the Details form and the blog editor, not yet in the visual builder.
- **Migration.** A new table, `hatamoto_entry_refs` (expand-only). The job fills it a few minutes after start, or run `hatamoto refs rebuild`. **Rollback floor:** unchanged; the old binary ignores the table and the next rebuild repairs it.

## Next release: forms keep less about the visitor, and plugins can veto a submission or delete their copies

- **What.** A form with **No IP** now also keeps the visitor's browser (user agent) and the page they came from (referrer) out of the stored submission, not only the address. The page the form sat on stays. The site's own request log also leaves out the address and browser of a send to such a form.
- **What.** Each submission stores the wording of every consent box the visitor ticked (its label, link and a short version code), so a later edit of the form does not change what was agreed to. The submission drawer shows it. It is kept under No IP and left out when the form stores no answers.
- **What.** Plugin SDK 0.39 adds two hooks for plugins that hold `forms.read`. The action `form.submission.purged` names the ids of submissions that were deleted, purged at the end of the retention period or removed with their form (ids only, no answers), so a plugin that copied them can delete its copies. The filter `form.submit.before` runs after a submission passed validation and before it is stored or mailed; a plugin that returns `guest.Reject(reason)` refuses it with HTTP 422 and the reason, and a plain form post returns to the page with the form error. Any other failure of the filter lets the submission through, and the host calls it only when a plugin registered it. A plugin that uses them declares `^0.38`.
- **Compatibility.** Submissions stored before the upgrade keep what they have. Plugins that do not use the new hooks, and every plugin built for `^0.5` to `^0.37`, behave as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the email log masks the owner's address

- **What.** Form notifications and the digest of automatic updates go to the owner's own address. The email log now keeps that address only masked (`a***@e***.com`), as it already did for mail to visitors. The first daily purge after the upgrade masks the entries already stored.
- **Compatibility.** An entry with a masked address has no Resend, so the digest mail can no longer be sent again from the log. The form notification never had a stored body.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: plugin hooks keep their time under a burst of page loads

- **What.** At a few hundred page loads at once, plugin hooks (builder data, JSON-LD, head output) could time out and be switched off for a while. Two causes are fixed. The first call on a new plugin instance runs the plugin's own runtime start inside the hook's timeout; that call now gets up to one second more. And a deadline shared by several plugins on a hook (the 500 ms of builder data, for one) was split among every plugin on the hook, including those with nothing to do for the page; now only plugins that have work take a share.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: public plugin routes can be cached and revalidated

- **What.** A public plugin route keeps the `Cache-Control` the plugin sets when the request carries none of the plugin's cookies and the response sets none; before, a plugin that declared cookies was always `no-store`. Such answers send `Vary: Cookie`. A `GET` or `HEAD` answer is revalidated with `ETag` and `If-None-Match`: a match answers `304` with no body, and a cacheable answer without an `ETag` gets one from its body. A `304` no longer counts against the per-address limit of public plugin routes.
- **Safe by default.** An answer that sets a cookie, or to a request that carries one of the plugin's cookies, or one built from a visitor key, stays `no-store` or `private`.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WordPress import says plainly what is missing

- **What.** When the old site stops answering during an import, the report and the list of earlier imports now say **Incomplete** instead of **Completed**, with the number of missing files, the reason in words and what to do. Before, there was a green badge above a list of network errors.
- **What.** Private pages and pages with a password are named in the scan and the report, with a link to the draft. A site behind a password of the host or a staging copy gets advice that fits, no longer the advice for a security plugin. A scan of an export file says that the SEO values of categories and tags do not come with it. Notes such as "%%page%% in Title template: post is approximated" are now sentences, one per variable.
- **Compatibility.** Reports of earlier imports keep their old text and badge. In `--json` output a failed file has `"unreachable": true` when the old site did not answer.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a plugin that traps once is tried again on a new instance

- **What.** When a plugin's code traps in a filter, a template function or a `GET` or `HEAD` route, the call now runs once more on a new instance before it fails, so a rare crash of the plugin's runtime no longer shows as a 502 or a missing part of a page. The trapped instance is dropped as before. A timeout is not repeated, and actions and `POST` routes are never run twice. A trap that the retry cures does not count towards the 30-second pause of a failing hook.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: guides that match the screens, and Hobart as a time zone

- **What.** The backup guide shows how to restore with Docker. The first-run guide names the **Finish setup** button, and the redirect guide the **Save redirect** button. Australia/Hobart is in the list of time zones.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the address check of a command line import asks twice

- **What.** `hatamoto import` with `--audit-url` reported addresses as "answers 404" that forward correctly a minute later: a running site reads new redirects once a minute, and the check asked before that. Addresses that fail are now asked for once more after 65 seconds, and only those that still fail are reported.
- **Compatibility.** A run with failed addresses takes about a minute longer. The check in the import wizard is as before, as it never had this problem.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: plugin errors meant for administrators are not imported

- **What.** The WordPress import signs in as an administrator, and two plugins (Instagram Feed and Custom Facebook Feed by Smash Balloon) print error messages into a page that only administrators see. Those messages were published as part of the page. They are now left out, and the scan names the pages they were on.
- **Compatibility.** Pages imported earlier keep the message until you import again or remove it in the editor.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: pages at /media/ open, and imported pages leave the server's own addresses

- **What.** A page called Media, and pages under it such as `/media/press`, now open; before, the file route answered them with a JSON error. A stored file still wins, and uploads are served as before. A WordPress import gives a page at an address the server keeps (`/api`, `/admin`, `/auth`, `/plugin-ui`, and without the trailing slash `/health`, `/ready`, `/mcp` and addresses directly under `/preview` and `/fonts`) a free one such as `/api-page`. The scan and the report name the old and the new address.
- **Compatibility.** A missing address under `/media/` that has the shape of a page answers with the site's 404 page, not JSON, and asks for the site password or age check when one is on. So does a file without an extension that was put in the media storage by hand. A repeated import moves pages an earlier import left at such an address. `import wordpress` exits non-zero when it lists one, as for any old address it cannot redirect.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WordPress import names the widgets it leaves behind

- **What.** The scan and the report of a WordPress import now say which sidebar and footer widgets are not imported. With an application password they name each widget by area. Without one, they name the widgets that show on the old site's home page and on one post. For an export file they say that widgets are not in the file.
- **Compatibility.** Nothing else about an import changes. A scan by address makes up to two more requests to the old site.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WordPress import keeps the colours of the old theme's palette

- **What.** Blocks coloured from the WordPress theme's palette (text, background, border and gradient) keep their colours. The import reads the values from the old site's home page, then from the global styles, and writes one rule for each colour in use into Theme > Additional CSS, in a marked block. WordPress's own default colours get their WordPress values. Coloured words inside a line keep their colour too. Items that use a colour the import could not find are counted and listed under the items to review, with the name of the colour.
- **Compatibility.** Sites that are already imported change only when the import is run again. A new run replaces the marked block unless someone edited it; then it stays as it is and the report says so. A site with content of its own keeps its Additional CSS, and the report says that the colours were not set. An import from an export file reads the colours from the old site, so keep that site online until the import is done.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the date of an imported latest posts list has its own line

- **What.** An import over the old site's address wrote the dates of a latest posts or latest comments block right against the title ("The last pour of the yearDecember 20, 2026"). They now stand on a line of their own, as in WordPress.
- **Compatibility.** Pages imported before keep what they have: import again to change them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported product cards lose their prices and dead cart buttons

- **What.** An import from a WordPress address read WooCommerce product blocks and shortcodes as they looked that day, often on the home page: prices that go stale and **Add to cart** buttons with no shop behind them. Prices, sale badges, ratings, stock and cart buttons are now taken out. The picture, the name and the link of each product stay, the default theme lays them out as a grid, and the scan and the report list the page under **Pages to review**.
- **Compatibility.** Prices in the owner's own text and tables are not touched. Pages imported before keep what they have: import again to clean them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a second WordPress import keeps the categories you chose and the redirects you changed

- **What.** A re-import reset the categories and tags chosen here for a post, and the target of an imported redirect that was changed here, also with **Keep my edits on re-import**, and the report did not say so. With that option on they now stay. Without it they are replaced as before, and the report lists each one under **Edits made here**. What changed in WordPress still comes across when nothing was changed here.
- **Compatibility.** Changes are recognised from the second import after this update on: the first one records what it writes. An imported redirect that was switched off stays off, as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: events keep their dates on the move from WordPress

- **What.** An import reads the details of events made with The Events Calendar. The date, the time, the place and the cost are written at the top of each event's text, and the date is its excerpt when it had none, so a list of events shows it. Over the site's address the events that are over come too: WordPress hides them from its REST API, and they were missing without a word. The list of events answers at `/events/` as before. The scan and the report say what comes across, and name events without a readable date.
- **Compatibility.** The venues and organizers of the plugin start unchecked in the import options, like other plugin content: they had no page in WordPress and became public pages here. A second import writes the details into events of an earlier one, except those you edited with **Keep my edits** on.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the blog link stays in the menu after an import from an export file

- **What.** A menu item that links to the page listing the posts, and shows that page's own title, arrived without a name and without a link: a gap in the header. It now has the page's title and links to the blog here.
- **Compatibility.** New imports and re-syncs only. For an earlier import, edit the item in Menus or import again.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor's Basic Gallery and the links of its boxes are imported

- **What.** From an export file, the pictures of an Elementor **Basic Gallery** were left out and the report counted the gallery as imported. They now arrive. A picture box or an icon box with a link and no button (a phone number, for example) keeps the link on its picture and its title. A picture keeps the caption typed in Elementor.
- **Compatibility.** New imports and re-syncs only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WordPress import keeps the SEO values of categories

- **What.** An import over the site's address reads the search title, the description and noindex that the owner gave a category, a tag or another term, and stores them on the term. Before, they were lost, and hidden categories opened to search engines. One hidden category also hid the whole blog page: the import took it for a rule about all archives. That setting now follows the page that lists the posts.
- **Compatibility.** A term that has SEO values here keeps them on a re-sync. A site imported before with **Noindex: archives** set by mistake keeps it: turn it off in Settings > SEO. An export file does not hold these values.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: more SEO values come from a WordPress export file

- **What.** From an export file: a page whose only Rank Math or SEOPress value is a canonical address keeps it, Slim SEO's titles, descriptions, canonical addresses and noindex are read, and the #tags in All in One SEO titles are filled in instead of being printed. All in One SEO keeps canonical addresses and noindex out of the export file: the scan now says so, because a hidden page would be open to search engines. With All in One SEO's settings file, a site no longer gets the name "#site_title".
- **Compatibility.** New imports and re-syncs only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported forms show the consent sentence, and a prompt is not an answer

- **What.** The sentence next to a consent box of a WPForms, Gravity Forms or Elementor form was kept in the form but never shown: the visitor saw one word such as "Consent". It is now the box's label, or the text under it when it is over 200 characters. In a Contact Form 7 dropdown with `first_as_label`, the first line ("Choose one") is now a prompt that cannot be sent.
- **Compatibility.** New imports only. Forms imported before keep their labels: edit them in Forms, or import again.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a second WordPress import keeps old addresses and category edits

- **What.** An import of a part of a site (only the pages, say) removed the redirects of everything it did not hold, so old post addresses answered 404. They now stay; a redirect is removed only when a page here answers at its path, or when the import holds the item and its old address changed. When a post or a category was renamed here and an import restored the WordPress name, the redirect of the rename sent visitors to an address that no longer exists: it is now retired. **Keep my edits** also covers a category's name, address and description, and the report lists categories that were edited or deleted here, instead of overwriting them without a word or reporting "term not found".
- **Compatibility.** Edits of categories are recognised from the second import after this release on, because the import has to note their state first.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: addresses that WordPress still forwards after a rename keep working

- **What.** WordPress remembers the earlier addresses of a renamed post and forwards them. An import from an export file now makes a redirect for each of them. Before, they answered 404 and nothing said so.
- **Compatibility.** A page that answers at such an address here wins, and so does a redirect of your own. An import over the site's address cannot read the earlier names: WordPress does not offer them there.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the import wizard keeps page addresses for every permalink setting

- **What.** For a WordPress site whose post addresses hold a number, a category or an author, or that uses plain links, the wizard preselected **Keep this site's URL patterns**. That also moved every page below another page to the top level and left the blog page at a 404 while the menu still linked to it. The WordPress structure is now the preselected choice, as it is on the command line, and the text says what moves.
- **Compatibility.** Only the preselected option changes. A site with content of its own keeps its patterns as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the first click in a long text no longer moves the page

- **What.** In a content form, the first click into a text longer than the screen scrolled the page by up to 490 pixels. The cursor then ended somewhere else, and typing could replace a picture. The scroll is meant for small fields hidden behind the save bar; a click into a text editor no longer triggers it.
- **Compatibility.** Fields reached with the keyboard still scroll clear of the save bar.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WordPress import keeps comments closed where they were closed

- **What.** Turning comments on after a WordPress import put a comment form on every imported page. An item that takes no comments in WordPress now arrives with its own setting: **closed** when it shows comments, **hidden** when it has none. This works from an export file and over the site's address.
- **Compatibility.** An item that already has a comment setting keeps it, also on a re-sync.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the shade over an imported cover picture shows again

- **What.** Current WordPress writes the shade of a Cover block before its picture. The default theme then painted the picture over the shade, so white text on a light picture could not be read.
- **Compatibility.** Covers with the older order look as before. The default theme's stylesheet changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: MP3 files without an ID3 tag are accepted

- **What.** An MP3 that starts with sound instead of an ID3 tag was refused as "not a real .mp3 file", on upload and in an import. It is now recognised by its audio frames.
- **Compatibility.** Nothing that was accepted before is refused.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: an export file import finds the blog page of a site with many plugins

- **What.** An export file does not say which page shows the posts, so the import asks the old site. On a site with large plugins such as WooCommerce the answer was over the size limit, the import went on without a word, and the blog page arrived empty. The import now asks for the few values it needs, copies the time zone from the same answer, and says so in the report when the site does not answer.
- **Compatibility.** A first import from a file now sets the site's time zone, as an import over the site's address does.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor columns keep their widths

- **What.** Elementor columns came out equal in width in two cases. Over the site's address every row did: a 66/33 section became 50/50, and so did a row of containers set to 70% and 30%. From either source, a column whose width the owner dragged by hand got the section's default split instead. The import now reads the split from the column's class, the dragged widths and container widths from the page's own Elementor stylesheet over the site's address, and the dragged width (`_inline_size`) from an export file. The builder's columns take widths in twelfths, so 70/30 becomes 2fr 1fr (67/33).
- **Compatibility.** New imports only. Phones still show one column.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: colours picked with a custom colour picker stay

- **What.** A WordPress group, pattern or paragraph coloured with the block editor's custom picker, and text coloured in the classic editor, lost its colour on import: the colour is an inline `style`, and page text dropped every `style` attribute. Page text now keeps `color` and `background-color` when the value is a plain colour (`#f4ead8`, `rgb()`, `rgba()`, `hsl()`, `hsla()`). Everything else in a `style` attribute is still dropped: other properties, colour names, `var()`, `url()` and gradients. This applies to page bodies, rich text blocks in the builder and rich text fields, whoever writes them. In dark mode, text on a block with its own background keeps the light-mode ink, as the background keeps its colour.
- **Compatibility.** Content saved before the upgrade has no style attributes left, so it looks the same; import the WordPress site again (or re-sync) to bring the colours back. The theme stylesheet changes in one rule, so its cache-busting name changes.
- **Migration.** None. **Rollback floor:** unchanged. An older binary drops the colours again when it renders or saves the text.

## Next release: classic audio, video and playlists come across from an export file

- **What.** The classic editor's Add Media button writes `[audio]`, `[video]` and `[playlist]` shortcodes, and WordPress draws the players when it shows the page. An import from the site's address already kept them (an audio player, a "Play the video" link, a player per playlist track). An import from an export file removed them with their files and listed "shortcodes removed: audio, video". It now gives the same result as an import from the address, from the file each shortcode names and the files a playlist lists by id. A shortcode that names no file is removed and listed as before.
- **Compatibility.** Imports from an export file only. A page with a video is listed for review ("video player replaced by a link to the file"), as from the address.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: maps and players in an embed tag are reported when an import removes them

- **What.** A WordPress page can show a map or a player in an `<embed>` or `<object>` tag; Spectra draws its Google map block that way. Page text keeps neither, so the import dropped them without a word, and a page that lost its map was not listed for review. They are now removed by the import itself and named on the page's line ("embeds removed: embed https://maps.google.com/maps?q=40%20Harbour%20Street..."), like an iframe from another site. A YouTube or Vimeo address in one becomes the usual player.
- **Compatibility.** New imports. Pages with such a tag are listed for review where they were not before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: gallery links to attachment pages reach the picture

- **What.** A classic WordPress gallery links each picture to its attachment page (`/gallery-chain/`) unless the owner chose otherwise, and an image block can do the same. Those pages are not imported, so after the move every such link ended on "page not found", and the old site check counted them as "not imported". The import now points the link at the imported picture, and the old attachment page address gets a redirect to it, which is what WordPress 6.4 and later does itself. A link written as `?attachment_id=40` is pointed at the picture too.
- **Compatibility.** New imports and re-syncs. A picture that could not be imported keeps its link, and the old site check still asks about it.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a live import keeps the social description the owner set

- **What.** An import over the site's address kept a page's social title but dropped its social (Open Graph) description, because a plugin's default could not be told from one the owner typed. On the test site every SEO plugin (Yoast, Rank Math, SEOPress, All in One SEO, The SEO Framework) printed the page's meta description as `og:description` unless the owner set another, and Yoast printed the excerpt when a page had no meta description. So a social description that differs from a meta description the page has is now kept in the page's **Social description** (`og_description`); one on a page without a meta description is still left out. Before, "Striped lawns, tidy edges and no mess left behind." became the meta description "Weekly or fortnightly lawn mowing..." when the page was shared.
- **Compatibility.** Imports over the site's address. A re-sync fills the field on pages an earlier import created. Export files were already read this way for Yoast, Rank Math and SEOPress.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the import report names the pages whose X (Twitter) image did not come across

- **What.** Yoast, Rank Math, All in One SEO, SEOPress and The SEO Framework let an owner give a page its own X (Twitter) image, title and description, apart from the social ones. Hatamoto has one set for every network, so these were dropped and the report said nothing. They still do not come across, since there is no field to hold them, but the report's **SEO settings > Not mapped** list now names the pages that had them and says what X shows instead: "X (Twitter) image and title set apart on 1 page (Lawn Mowing): not carried, as X shows the share image and text of each page here (its SEO panel)". The values are read from the page head and Yoast's REST data, or from each plugin's post meta in an export file; Rank Math's count only with "Use Data from Facebook Tab" off.
- **Compatibility.** Report only. Nothing imported changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the URL audit lists a form plugin's own addresses apart

- **What.** Some form plugins keep their forms in a post type of their own, and WordPress lists them in its sitemap (MetForm's `/metform-form/tree-pruning-enquiry/`, for example). The import leaves those records out on purpose, since they are not pages, yet the URL audit counted their old addresses among those that "do not resolve", next to real broken links. The scan now notes which sitemap addresses belong to such a post type, and the audit lists them under "Addresses left out on purpose" with a neutral count in the bar. Anything other than a 404 on such an address is still a failure. `hatamoto import wordpress --audit-url` prints them apart and no longer counts them as problems.
- **Compatibility.** Imports over the site's address, for sitemaps named the way WordPress, Yoast, Rank Math, All in One SEO, SEOPress or Slim SEO name them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported forms keep their captcha switched on

- **What.** A form that had a captcha in WordPress came across without a spam check. Contact Form 7's reCAPTCHA or Turnstile integration, which guards every form of the site, was dropped with no word in the report; the other form plugins only said "turn on captcha for this form". The import now switches the form's spam check on. For Contact Form 7 it finds the integration on the site's home page when it reads the site's address, and a `[turnstile]`, `[recaptcha]` or Really Simple CAPTCHA tag in a form counts too; a WPForms form's "Enable CAPTCHA" setting counts as well. The captcha keys cannot come across, since they live in the plugin's settings: the scan's Forms row and the form's report line say to set them under Forms > Spam protection. Until keys are set the form takes submissions unchecked, and the form's settings and Spam protection say keys are missing.
- **Compatibility.** New imports only. A form an earlier import created keeps its settings; a re-sync does not change imported forms. On a site that already has captcha keys, the imported forms ask visitors for the check straight away.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WordPress re-sync keeps the site settings you changed

- **What.** A re-sync of a WordPress import put the WordPress tagline back over one the owner had changed here, and did the same to the home page, the trailing slash setting, the Additional CSS and the global SEO settings, with no line in the report. The import now records what it left in each site setting it writes. A re-sync refreshes a setting only while it still holds that value; a setting changed here stays, and the report lists it under **Settings changed here** by its admin name, with the value here and the one WordPress has (`kept_settings` in the command's JSON). Settings nobody changed still follow WordPress. Resuming an interrupted first import sets everything up as before. A site moved with two export files, one for the pages and one for the posts, gets the settings of both. See [WordPress import reference](site/migrate-contribute/wordpress-import-reference.md#re-runs-and-re-sync).
- **Compatibility.** For a site imported before this release the import has no record yet: its first re-sync keeps every setting that differs from WordPress and lists it, and records the ones that match. Change a listed setting by hand to take the WordPress value. A site with content of its own is unchanged: the import never writes its settings.
- **Migration.** None: the records are rows of the existing import map (`kind = 'setting'`). **Rollback floor:** unchanged. An older binary ignores those rows and overwrites the settings on a re-sync, as before.

## Next release: the WordPress import names sticky posts

- **What.** A post WordPress pinned to the top of the blog (a sticky post) lost its pin on import, and nothing said so. Hatamoto has no pinned or featured posts, so the post still comes across as an ordinary post, listed by its date; the scan and the report now name the sticky posts and say this, and the flag is kept in the post's import metadata. Both an import from the site's address and one from an export file read it. See [What does not come across](site/migrate-contribute/wordpress-not-imported.md).
- **Compatibility.** Imports only; nothing changes on the site.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WooCommerce import keeps the shop address, drops dead menu links and says what stays behind

- **What.** The cart, checkout and My account pages were already left out by default. The import now also finds them under another name or address, from WooCommerce's own page settings (read with an administrator's application password), and leaves out the menu items that linked them, with a warning: those were links to a page that answers 404. The shop page is a draft, so its address lists the products, and a menu item for it links there. When WordPress showed the shop page on the front, the site keeps its own home page and the report says why. An order tracking page is a draft. The scan has a **Shop** line, also in the report and the command line summary, that says shop functions do not come across, which pages are left out, and that products come across as pages without prices or an Add to cart button; products count as small losses instead of "without changes". From an export file, WooCommerce's bookkeeping taxonomies (`product_type`, `product_visibility`, `product_shipping_class`) are no longer imported: they made public archives such as `/product_type/simple/`. Part of #826.
- **Compatibility.** Imports only. With `--woo-pages` the cart, checkout and account pages come back as drafts, not published.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor headings and text keep their colour

- **What.** The colour an owner gave an Elementor heading or text widget was dropped on import from an export file. The usual case is white text over a section's photo, which came out in the theme's dark text colour, hard to read on the photo. The colour now comes across: a global colour of the site (primary, accent, text) as the matching theme colour, any other as the colour itself.
- **Compatibility.** New imports from an export file. Over the site's address the colour sits in the page's stylesheet and is not read yet.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor sections keep their background over the site's address

- **What.** Imported over the site's address, an Elementor section or container lost its background picture, its background colour and its padding: a hero with a photo became a few lines of text on the page background. These live only in the page's own Elementor stylesheet, which the import already reads for row directions. It now also reads the background picture (a single `url()`), the background colour and a padding in pixels for each section, column and container. The picture is the one imported into the media library.
- **Compatibility.** New imports over the site's address only; an export file already carried these. Gradients, shading layers, background videos and paddings in other units are still not read.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the scan suggests the export file for Elementor pages

- **What.** Over the site's address the import reads an Elementor page as the site shows it, so part of its layout is lost: a section's background picture, colours and sizes. The export file holds Elementor's own layout, which comes across in full. The wizard recommends the site's address, and nothing told the owner of an Elementor site to choose the file. The scan of the site's address now warns when it finds Elementor pages, names how many, and gives the steps: in WordPress, Tools > Export, All content, Download Export File, then "From an export file" on the first step of the import. The import guide says the same under "Before you start".
- **Compatibility.** Scan text only; the import itself does not change.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor pictures keep the size the owner chose

- **What.** An Elementor image set to a smaller size than its column (Thumbnail, Medium, a custom size) filled the whole column after the import: a 300 pixel Medium picture became 380 pixels wide in a three-column row. It now keeps that width, at most: 150 pixels for Thumbnail, 300 for Medium, 768 for Medium Large, 1024 for Large, the custom width for a custom size. Over the site's address the width is the one the page showed. As in Elementor, the picture sits in the middle of its column unless it was aligned left or right. On phones it still shrinks to the screen.
- **Compatibility.** New imports only. A full-size picture fills its column as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: rebuilt Kadence and SiteOrigin buttons keep their alignment

- **What.** From an export file, Kadence buttons and SiteOrigin button widgets are rebuilt from their saved settings. A row of Kadence buttons set to the centre or the right, and a SiteOrigin button set to the centre or the right, came out on the left. The rebuilt row now carries the alignment (Kadence's row alignment, SiteOrigin's Design > Align), which the theme already lays out as it does for WordPress's own Buttons block.
- **Compatibility.** New imports from an export file only. Over the site's address these buttons arrive as the page rendered them, as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: links in builder rich text follow a renamed page

- **What.** A link to another page in a page body points at that page's current address: after a rename the page renders with the new one. Rich text blocks of a page made in the builder (an imported Elementor or Divi page, or text written in the builder's rich text block) kept the old address, which then reached the page only through the redirect the rename leaves behind, or not at all once that address belonged to another page. They now follow the rename the same way.
- **Compatibility.** Rendering only; nothing stored changes. Builder buttons, linked images and linked boxes hold an address typed in the inspector, not a page, so they still point at the old address and reach the page through the redirect.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor icon lists keep their links and icons

- **What.** An Elementor icon list became a plain bulleted list: links on its items (a phone number, an email address, another page) were dropped, and so were the icons. A list with a link on any item now comes across as a bulleted list in rich text whose items keep their links; links to pages of the old site point at the imported pages. A list without links keeps its icon when every item shows the same one and the builder's list has a match for it (a tick, an arrow, a clock, an envelope and others). The page's line in the report says how many icon lists show plain bullets instead of their icons, as the builder's list holds one icon per list and none next to links.
- **Compatibility.** New imports, from an export file and from the site's address.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: button labels sit in the middle of the button

- **What.** On a page made in the builder, a button's label sat at the top edge of the pill, with empty space below it. The theme centres the label with `display: inline-flex`, and the builder's own stylesheet, which loads after the theme, set buttons back to `inline-block`. Buttons keep `inline-block` (the Display setting offers no inline-flex), and the builder now centres the label with `align-content: center`, so it sits in the middle whatever height a theme gives its buttons. A button made wider than its label, for example one stretched across a column, also centres the label across.
- **Compatibility.** CSS only, on every builder page and in the builder canvas. A label alignment set on a button in the builder still wins. Browsers from before 2024 ignore `align-content` on a button and show it as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: classic WordPress galleries are laid out as a grid

- **What.** A gallery made in WordPress's classic editor (`[gallery]`) comes across from the site's address as the markup WordPress draws: a `gallery` box of `gallery-item` figures with its column count in a class. The default theme had no rules for it, so the pictures stood one under the other down the page. It is now a grid with the gallery's own number of columns, two columns on a phone, and thumbnail galleries show square pictures as they did in WordPress. Captions sit under their picture.
- **Compatibility.** CSS only, in the default theme's WordPress styles. Pages that hold a classic gallery look different (as they did in WordPress); nothing else changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: import warnings no longer paste the old site's error pages

- **What.** When the old site answered a request of the WordPress import with an error, the warning in the scan and the report carried the whole answer: the JSON of a refused REST request (`{"code":"rest_user_cannot_view",...}`), or the HTML of the web server's 404 page. A warning now says in words what the old site did ("the old site refused to show ... (HTTP 401)", "has nothing at", "failed to answer"), and quotes only WordPress's own message or the title of an error page. An answer that is a web page where data was expected (a maintenance or sign-in page) is named as such. A site without a `robots.txt` no longer gets a warning about it, since there is nothing to carry over.
- **Compatibility.** Wording only. The `--json` output carries the same warnings with the new text.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Spectra FAQs and image galleries come across from an export file

- **What.** Spectra draws some of its blocks in PHP, so WordPress saves them as settings with no HTML. An import from an export file removed them without a word: an FAQ lost every question and answer, and an image gallery its pictures. The import now rebuilds FAQ items, image galleries and buttons from their settings and lists the page for a look ("rebuilt from their saved settings, check the look: Spectra FAQ item x2"). The Spectra blocks that cannot be rebuilt from the file (a Google map, a post grid, carousel or timeline, a category list, a table of contents, a Lottie animation, a form styler) are named on the page's line ("missing from the export file, add again by hand: Spectra Google map of 40 Harbour Street").
- **Compatibility.** Imports from an export file only; an import from the site's address already reads the drawn page.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Word, Excel, PowerPoint and ZIP files in the media library

- **What.** The media library now takes Word, Excel and PowerPoint files (`.docx`, `.xlsx`, `.pptx`), OpenDocument files (`.odt`, `.ods`, `.odp`) and ZIP archives, the files a site offers as downloads. Each upload is checked to be the document its name says (the same check form uploads make), and it is always served as a download under its own type, with `nosniff` and a sandbox policy, never opened in the browser. A WordPress import copies them too, so the links to a booking form or price list keep working; before, the import refused them as "invalid mime type" and turned their links into plain text without a word in the docs. Files the library still refuses (Office 97-2003 `.doc`, `.xls`, `.ppt`, macro-enabled files) are named in the import report in plain words, with what happened to their links and what to do.
- **Compatibility.** No change for files already stored. Legacy and macro-enabled Office files stay refused. A static export already sends files of these types as downloads.
- **Migration.** None. **Rollback floor:** an older binary serves a stored document as a generic download (`application/octet-stream`); nothing is lost.

## Next release: classic galleries come across from an export file

- **What.** An import from an export file removed every classic `[gallery]` shortcode, and its pictures with it; the report said only "shortcodes removed: gallery". The gallery is now rebuilt from the attachments in the file, as WordPress builds it: the pictures its `ids` name, in that order, or without `ids` the images attached to the page or post. Columns, `exclude`, `orderby`, `order` and `link="none"` are followed, captions show under the pictures, and each picture links to its file. A picture the file does not hold is named on the page's line of the report.
- **Compatibility.** Imports from an export file only; an import from the site's address already reads the drawn gallery. The gallery uses the block gallery markup, so it is laid out like a gallery made in the block editor.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the scan names Elementor only when a page uses it

- **What.** The import scan said "Page builders: Elementor: each page is listed below with what happens to its layout" on any site where the Elementor plugin was switched on, even when no page was built with it and nothing was listed below. The line now names Elementor only when a page or post uses it; otherwise it says "None found".
- **Compatibility.** Scan wording only. What the import does with Elementor pages is unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Contact Form 7's "sent" message comes across, and the report names Mail (2)

- **What.** After an imported Contact Form 7 form was sent, visitors saw Hatamoto's generic "Thank you for your submission!" instead of the message the form showed in WordPress (Messages tab, "Sender's message was sent successfully"). The import now makes that message the form's success message, over the site's address and from an export file. Its text is kept and any markup dropped, as for the other form plugins. Mail (2), the receipt Contact Form 7 can send the visitor, also stopped with no word in the report. The form's report line now says that Mail (2) was not carried and that **Email the visitor a copy** in the form's settings sends a receipt. The receipt is not switched on for the owner: Hatamoto's receipt has its own text, not the Mail (2) body.
- **Compatibility.** New imports only. A form an earlier import created keeps its message; a re-sync does not change imported forms. A form whose Mail (2) is off reads as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: form mail shows the time in the site's time zone

- **What.** A form notification and a forwarded submission said when the form was sent in UTC ("Submitted: December 18, 2026 at 1:10 AM UTC"), whatever time zone the site was set to. They now show the site's own time and zone ("December 18, 2026 at 12:10 PM AEDT" on a site set to Sydney), in the HTML and the plain text part. A site with no time zone set keeps UTC.
- **Compatibility.** Mail only. The submission stored in the database, the export and the `form.submitted` hook keep the time as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress re-sync screens say it is a re-sync

- **What.** The screens of a WordPress re-sync spoke as if the import ran for the first time, or as if the owner used the command line:
  - The source step now says the application password has to be entered again (it is not kept after an import), or for a file import that a fresh export file is needed.
  - The scan says **This is a re-sync of your earlier import** instead of "This site is empty", and the report says the run updated the earlier import instead of "Target site was empty when the import began".
  - The line about items edited here names the **Keep my edits on re-import** switch (and `--keep-edited`) instead of the JSON keys `overwritten_edits` and `kept_edits`, and counts one item as one.
  - The wp-content addresses left in the text are listed under the title of their page, with a link to edit it, instead of the page's id.
- **Compatibility.** The command's JSON keeps `wp_content_left` as it was ("<entity id>: <address>") and adds `wp_content_left_in` (entity id, title and address of each) and `imported_items` in the scan report. A report of an earlier run shows its wp-content lines as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the chosen homepage shows under every theme

- **What.** A page chosen as the homepage in Settings > General is what `/` shows, also under a theme whose home layout lists the latest posts. Such blog themes showed their own front page at `/`, so the chosen page was nowhere on the site. This was the common case after a WordPress import of a site with a static front page, where two of the four looks offered in **Pick your look** hid the imported home page. When the theme's home layout leaves the page out, `/` now renders the page with the theme's page layouts, as WordPress does for "Your homepage displays: A static page". The engine tells by running the home layout once with and once without the page's content, per theme version and theme settings. See [Layout and template hierarchy](site/themes/layout.md#template-hierarchy).
- **Compatibility.** Only sites with a chosen homepage that has content, under a theme whose `home` layout does not print the page, change. Their `/` shows the chosen page instead of the theme's list of posts, with `.Kind` `single`. A theme that wants its home layout kept prints the page there (`{{template "page-body" .}}`); a theme setting that prints it, such as a "show the page's sections" switch, keeps it while on. Sites without a chosen homepage, and the built-in theme, are unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan says "1 published comment is"

- **What.** A site with one comment scanned with "1 published comments are not read over the site's address: to keep them, ...". It now says "1 published comment is not read ...: to keep it, ...".
- **Compatibility.** Wording only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: old WordPress date archives, page numbers and feeds keep working

- **What.** With the `legacy_wp_redirects` setting on, WordPress month and day archives (`/2025/03/`, `/2025/03/14/`) answered 404, and a day archive was sent to a post called `14`. They now go to the post archive, and so does a year archive (`/2025/`) unless a page or post has that slug. The page numbers and feeds WordPress adds to an archive or a post (`/category/news/page/2/`, `/blog/page/3/`, `/category/news/feed/`, `/some-post/feed/`) answer 301 to the archive or the post. The site feed (`/feed/`) goes to `/feed.xml` and `/feed/atom/` to `/atom.xml`, not to the post archive, so people who subscribed keep getting new posts. Every page target follows the trailing slash setting, so no old address takes two hops. See [The WordPress families](site/migrate-contribute/redirect-rules.md#the-wordpress-families).
- **Compatibility.** Only sites with `legacy_wp_redirects` on, which is off by default. An address that ends in `/page/<number>` or `/feed` now redirects there.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: old WordPress addresses are forwarded after a move, with a switch in the admin

- **What.** The built-in WordPress redirects (`legacy_wp_redirects`: old feeds, page numbers and dated addresses) could only be turned on with an API call and a session token, so after a move `/feed/` and `/page/2/` answered 404. The first WordPress import into an empty site now turns them on and says so in the report. Settings > General > URLs has a **Forward old WordPress addresses** switch to turn them on or off. A re-sync leaves the switch as the owner set it; an import into a site with content of its own never changes it and says where it is. On a site whose posts keep dated addresses (`/{year}/{month}/{slug}`) the switch no longer sends them to `/blog/...`. On a site without a page that lists its posts, `/page/2/` and the like answer 404 instead of a redirect to a `/blog` that does not exist. See [The WordPress families](site/migrate-contribute/redirect-rules.md#the-wordpress-families).
- **Compatibility.** New imports only; sites imported before keep their setting. The API field is unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: custom taxonomy archives keep their WordPress address

- **What.** A custom taxonomy's archives moved, behind a redirect, to an address named after the taxonomy: WooCommerce's `/product-category/bikes/` became `/product_cat/bikes/`, and a CPT UI taxonomy at `/region/coast/` became `/ride_region/coast/`. An import from the site's address now names the term kind after the base WordPress uses, so the archives keep their address and need no redirect. A base that is not one segment, is too long for a kind, is an address the site uses itself or belongs to another kind keeps the old naming, with redirects. An export file holds no term addresses, so there WooCommerce's product categories and tags take the bases WooCommerce ships with (`/product-category/`, `/product-tag/`); before, their old addresses answered 404 with no redirect. A taxonomy whose name cannot be a kind gives one warning instead of one per term. See [the import reference](site/migrate-contribute/wordpress-import-reference.md).
- **Compatibility.** New imports from the site's address. Terms an earlier import created keep their kind and addresses on a re-run. SEO title templates and noindex settings of a taxonomy follow the new kind.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan names post types the REST API hides

- **What.** A custom post type registered with "Show in REST API" off (CPT UI allows it) vanished from an import from the site's address: the scan said "100% import without changes", and the URL audit listed its old addresses as "answers 404" with no reason. The scan now reads the old sitemap's parts (`wp-sitemap-posts-testimonial-1.xml`, or an SEO plugin's `testimonial-sitemap.xml`), names each type the REST API does not show with its number of entries and an example address, and says an export file brings them. The audit gives those addresses that reason. See [What does not come across](site/migrate-contribute/wordpress-not-imported.md).
- **Compatibility.** Imports from the site's address only; an export file already carries every type.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported pages follow the site's title settings, or keep their old titles exactly

- **What.** An import from a WordPress site's address stored the rendered `<title>` of every page and post as its SEO title, including the many the owner never set (the plugin printed its template). With a "•" or "»" separator each one was also marked **Use this title exactly as written**, because the site-name check only knew the pipe, the hyphen, the en and em dashes, the middle dot and the colon. A later change of the separator or the site name in Hatamoto reached none of those pages. When the site name here differed from the old one, a title such as "Contact | Old Name" also got the new name added: "Contact | Old Name | New Name". Now, when the site name here is the old site title, a title the new site prints by itself (the item's title template, the home template on the front page, or the item title next to the site name) is not stored. A title that ends with the old site name keeps the owner's part, not exact, and the site adds its separator and name. A title without the site name stays exact. Titles from an export file, which the importer expands with " - ", are cut the same way. When the site name here is different (a site with content of its own, or the organization name the SEO plugin gave), an imported title that carries the old site name is kept whole and exact, so the move changes no title. Titles that already carry the site name after "•" or "»" no longer get it added twice.
- **Compatibility.** Imported pages print the same title as on WordPress in both cases. One exception, as before: when the site name here differs, a title the old plugin completed with the site name by itself (The SEO Framework without "Remove the site title", from an export file) ends with the new site name. A re-sync applies the rule to pages it updates; pages imported before keep their stored titles until then.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: old ?cat= and ?tag= addresses reach their archives

- **What.** A WordPress site on plain permalinks links its category and tag archives as `/?cat=3` and `/?tag=news`. After the move those addresses showed the home page. They now answer with a 301 to the archive the import made from that category or tag, as `?p=` and `?page_id=` already did for posts and pages. `?category_name=` and `?tag_id=` work too. An import from the site's address also made links to the home page in imported text and menus point at a category or tag archive. Over the REST API, every term of such a site has a link whose path is `/`, and the importer recorded it as that archive's old address. Links to the home page now stay links to the home page. The scan, report and docs say which old query addresses forward.
- **Compatibility.** The forwarding needs the WordPress term ids, which imports record from this release on. Run the import again (re-sync) to forward the `?cat=` and `?tag_id=` addresses of a site imported before. `?tag=` and `?category_name=` forward without a re-run. Home-page links already rewritten to an archive are corrected by the same re-run, on pages not edited since. Date and author query addresses (`?m=`, `?author=`) still show the home page.
- **Migration.** None. The id map gains rows of kind `term_id`. **Rollback floor:** unchanged. An older binary ignores those rows.

## Next release: the import's URL audit sees through a coming soon page

- **What.** With Site access on **Coming soon**, every address answers 200 with the coming soon page, so the WordPress and platform import wizards reported every old address as fine, whatever was missing. With **Maintenance** or **Password** every address failed. The wizard's audit now checks the pages behind the notice. Visitors still see the notice.
- **Compatibility.** Import reports only. `hatamoto import wordpress --audit-url` checks a running site from outside and still sees the notice: open the site or use the wizard.
## Next release: a WordPress re-sync keeps the menu changes you made

- **What.** **Keep my edits on re-import** (`--keep-edited`) covered pages and posts only: a re-sync put every menu back to the WordPress version and did not say so. A menu changed in Hatamoto since the last import is now left as it is with the option on. With it off the menu is overwritten as before, and the report lists it under **Edits made here**.
- **Compatibility.** Re-syncs only. The import remembers how it left each menu from its next run on, so changes made before that run are not recognised the first time.
## Next release: old WordPress picture and file addresses keep working

- **What.** After a move from WordPress, `/wp-content/uploads/2025/03/photo.jpg` answered 404 although the file was in the media library, so links from image search, other sites and old emails to pictures and PDFs broke. Those addresses now forward (301) to the imported file. A generated size (`photo-300x200.jpg`, `photo-scaled.jpg`) forwards to the original. A redirect rule of your own for the same address still comes first.
- **Compatibility.** Files imported before this release forward after the next re-sync. Addresses no import brought, and private files, answer 404 as before.
## Next release: help with the last step of a move, the site address

- **What.** A site moved to its real domain kept naming its test address in canonical tags, the sitemap, feeds and emails until someone changed **Settings > General > Site address**, and nothing said so. The launch checklist on the Overview has a **Site address** row that warns when the saved address is not the one you opened the admin on. Its **Search engines** row no longer reads as done while Site access keeps search engines out. The help under **Custom domain** says that the field does not connect a domain. The [move guide](site/migrate-contribute/move-your-site.md) lists every step of the switch.
- **Compatibility.** Overview, field help and docs only. The `www` form of the domain counts as the same address. Opening the admin by IP address or on localhost warns about nothing.
## Next release: a plugin's own content type no longer stops a WordPress import

- **What.** An import from the site's address stopped with "The scan did not finish" on a site with Popup Maker, or any plugin that serves a content type under its own REST address. Such types are now read where the plugin serves them, and a plugin type that cannot be read is left out with a line in the scan report. Records that WordPress shows no page for (galleries, venues, membership forms) became public pages and sitemap entries. They are now left out unless you choose them under **What to import**. Settings of Ultimate Member, Popup Maker and Easy Accordion are never offered.
- **Compatibility.** WordPress imports only. Finding the types without a public page needs the application password; without one, or from an export file, only the known plugins are recognised. Pages an earlier import made are not removed.
- **Migration.** None. **Rollback floor:** unchanged.
## Next release: links to a section of a page work after a WordPress import

- **What.** "Jump to" links, tables of contents, footnotes and buttons to a `#section` did nothing after an import, because the heading ids they point at were removed from the text, and a link to a section of another page lost its `#section` when the page was shown. Rich text now keeps an `id` on headings, `div`, `span`, `figure` and `table`, and links to other pages keep their `#section`.
- **Compatibility.** An `id` that holds spaces or symbols is still removed, and so is an `id` on any other element except footnotes. Pages imported before this release get their anchors back with a re-sync.
- **Migration.** None. **Rollback floor:** unchanged. An older version removes these ids again when a page is saved.

## Next release: an export file import names the blocks it cannot bring

- **What.** WordPress draws some blocks anew on every visit (latest posts, a search box, a query loop, most plugin blocks), so an export file holds no content for them. An import dropped them without a word and left headings with nothing under them. The scan report now lists them per page under **Pages to review**. Social icons come across as links, and the block editor's footnotes keep their text. A shortcode without settings, such as `[instagram-feed]`, no longer shows as typed: it is removed and listed like the others. The text `ngg_shortcode_1_placeholder` no longer appears where a NextGEN gallery was.
- **Compatibility.** WordPress imports only. A word in square brackets such as `[sic]` still stays, unless it is alone in a Shortcode block.
## Next release: a long menu takes a second line instead of leaving the page

- **What.** In the default theme a main menu with many items, common after a WordPress import, ran past the edge of the header on tablets and laptops: the last items could not be reached and the page scrolled sideways. The items now wrap onto a second line and the header grows with them. A jump link to a heading in the text now stops below the fixed header instead of hiding the heading under it.
- **Compatibility.** The default theme from 768 px up. A menu that fits on one line looks as before. The phone menu is unchanged. Themes with their own header styles are not affected.
## Next release: a re-sync names what was deleted in WordPress

- **What.** A post or page deleted or unpublished in WordPress after the first import stayed public in Hatamoto, and a re-sync did not say so. The import still never deletes, but its report now lists these items, in the card **Not in WordPress any more**, so you can remove them yourself.
- **Compatibility.** Only content types the new import read are compared: an export file with posts only says nothing about pages. The result of a run has a new field, `gone_at_source`.
## Next release: a coming soon page no longer becomes the SEO data of every page

- **What.** For most SEO plugins the WordPress import reads titles, descriptions and robots settings from the public pages. A site with a coming soon or maintenance plugin switched on answers every address with the same page, so every imported post took that page's title, and its `noindex` where it had one. The import now recognises a page that at least half of the addresses share, leaves its SEO data out and says so in the scan, with the advice to switch the plugin off and scan again. A site that answers 503 gets the same advice.
- **Compatibility.** WordPress imports from a site's address only. Yoast SEO is read another way and was not affected. A page imported with a wrong title before is corrected by a re-sync.
## Next release: the WordPress import asks again when a connection breaks

- **What.** A connection to the old site that broke in the middle of an answer was not retried. A cut in the list of categories left the site without categories, and a cut in the list of posts stopped the scan with "unexpected EOF". Such an answer is now asked for again, up to four times, like any other network error; files too. A site in maintenance mode that asks to be left alone for more than five minutes (503 with `Retry-After`) is no longer waited for at every address, which made a scan of seconds take minutes.
- **Compatibility.** WordPress imports only. A timeout while reading is still not retried.
## Next release: an export of posts alone keeps its categories and tags

- **What.** A WordPress export file made with **Tools > Export > Posts** lists categories and tags only on each post. The import dropped all of them without a word. They are now read from the posts, and the scan says that descriptions and parent categories need an export of **All content**. An export file also gave no redirect for the archive of a category or tag whose name is not in Latin letters (`/category/νεα/`), because its address changes on import; it does now.
- **Compatibility.** WordPress export files only. The old address of an archive is taken to be `/category/...` or `/tag/...`; a site that used other words needs a redirect rule.
## Next release: the import says what is wrong with an export file

- **What.** A WordPress export file that was cut short while downloading was refused as "not a WordPress export (WXR)" with an XML error. The import now says the file is cut short, where it ends, and to download it again. A ZIP or GZIP file gets the advice to unpack it. The site's RSS feed, saved by mistake in place of the export, ended on the error page "Scan report missing"; it is now named for what it is.
- **Compatibility.** Messages only. The same files are refused as before, except an RSS feed, which was accepted and then failed.
## Next release: editing an imported post keeps its layout

- **What.** Typing in the body of a post or page imported from WordPress flattened its layout: columns, covers and other wrappers went, and so did gallery pictures and audio players. The blog editor, the builder's **Body** box and the other rich text fields now keep every element you do not touch. Text inside a wrapper is edited in place, in a dashed frame; what cannot be edited as text is one block with an **Edit HTML** button. Classes, ids and colours of paragraphs, headings, lists and links are kept too, and a list item gets no extra paragraph, which made lists wider. A phone or mail link no longer opens a new tab after an edit. A gallery made in the blog editor no longer turns into one picture when the post is opened again.
- **Compatibility.** A body without such markup is edited and saved as before, apart from list items: their text is saved without a paragraph around it. A body that an earlier version already flattened is not repaired: restore it from **Versions**.
- **Migration.** None. **Rollback floor:** unchanged. An older binary flattens such a body again when it is edited.

## Next release: Still AVIF originals in the media library

- **What.** Upload, replace, plugin staging and the image picker accept still AVIF images. Copies are made with the existing encoder. AVIF sequences and HEIC/HEIF are unchanged. There is no fallback for browsers that cannot show AVIF, and metadata is not removed from AVIF files.
- **Compatibility.** Sites with AVIF files in the library see them in the image picker and in the image count of the rebuild job.
- **Plugins.** `StageBlob` and attach accept still AVIF. The signature is unchanged.
- **Migration.** None.

## Next release: Site design tokens on section-only pages

- **What.** Changes to design tokens now reach theme sections even on pages that use no native builder blocks.
- **Compatibility.** Only themes that enable `builder.tokens` and sites with custom token values are affected.
- **Plugins.** None.
- **Migration.** None.

## Next release: MCP sign-in connections act within the person's role

- **What.** An MCP client connected by signing in now publishes, unpublishes or changes live content directly only for a person who may decide reviews: with the built-in roles, Owners, Editors and Reviewers. For Authors and Contributors a publish request or a change to live content waits for review when the site has a review rule, and is refused with the reason when nothing holds it. Every refusal names the role and the next step, for example `forbidden: your role (Author) cannot publish through an MCP client. Publish it in the admin, or ask an editor.` The consent screen tells Authors, Contributors and Read-only people what the connection cannot do. `tools/list` is unchanged. The MCP guide has a table of what each role may do.
- **Compatibility.** An Author connection that published directly now gets `pending_review` or a refusal. Owner, Editor and Reviewer connections, API keys and admin rights are unchanged.
- **Plugins.** None.
- **Migration.** None.

## Next release: Shorter first pause for failing plugin hooks

- **What.** A plugin hook that traps or times out three calls in a row is now skipped for 5 seconds instead of 30. If it fails again right after the pause, the pause doubles (10, 20, then 30 seconds at most), and one successful call resets it. A short burst of timeouts on a busy host therefore blanks builder data, JSON-LD or head output for seconds, not half a minute, while a hook that stays broken is still probed only every 30 seconds. Time spent waiting for a free instance is never counted against the hook timeout.
- **Compatibility.** Host behaviour only; no API, manifest or SDK change.
- **Plugins.** None.
- **Migration.** None.

## Next release: Tunable limit for public plugin routes

- **What.** The limit on public plugin routes (`/p/<plugin>/...`) is set with `HATAMOTO_PLUGIN_PUBLIC_RATE` (requests per second per client address) and `HATAMOTO_PLUGIN_PUBLIC_BURST`. The defaults stay 10 and 30. Many visitors behind one address, such as a school or venue Wi-Fi, share one allowance, so raise the limit for those sites. A value that is not a number from 0.1 to 1000 (rate) or a whole number from 1 to 1000 (burst) stops the server at boot.
- **Compatibility.** No change unless you set the variables.
- **Plugins.** None.
- **Migration.** None.

## Next release: Plugin mail links hidden in the email log

- **What.** A plugin mail sent without `private` no longer leaves a usable link in the email log. In the logged copy every http and https link keeps its host and the rest (path, query, fragment) is replaced by `[hidden link]`, for example `https://example.org/[hidden link]`. The mail itself is sent unchanged. An entry where something was hidden says so and has no Resend. Entries stored before the upgrade keep their bodies until the 30-day retention removes them, and plugins should send mail that carries a secret with `private`.
- **Compatibility.** No API change. Entries written before the upgrade keep their links until the body period ends.
- **Plugins.** None. The mail is unchanged; only the log copy differs.
- **Migration.** None.

## Next release: Connected apps lists

- **What.** A person sees the MCP clients connected as them under Your profile > Connected apps, and owners see every connection under Settings > Integrations > Connected apps. Each row has Disconnect, and both lists have an empty state. The consent screen warns that "Read and edit" lets the app change content as the person. The consent audit entry now says error when the server failed, instead of reporting a refusal.
- **Compatibility.** API keys are unchanged.
- **Plugins.** None.
- **Migration.** None.

## Next release: MCP clients can finish signing in

- **What.** With the switch on, the public `GET /oauth/authorize` checks an MCP client's request and shows a "Continue to sign in" page that leads to the admin sign-in and then the consent screen. MCP clients can now finish signing in end to end. The consent screen says the app chose its own name and this site has not verified it, and shows where Allow sends you. Redirect addresses whose host cannot be converted to ASCII are refused at registration.
- **Compatibility.** API keys are unchanged. A client registered earlier with such a redirect host now gets an error page at the consent step. The switch stays off by default; turning it on lets a registered client learn the admin address, as ADR 0020 says.
- **Plugins.** None.
- **Migration.** None.

## Next release: MCP sign-in consent screen

- **What.** With the switch on, a signed-in person sees a consent screen under the admin address. It names the MCP client and where it returns to, shows the person's name and role, and offers "Read only" or "Read and edit" (owner-only scopes are left out for other roles). Allowing or cancelling is written to the audit log. A refresh-token replay inside the 30-second grace window now re-checks the person's current role. Revoking a connection drops its cached tokens at once, and a rare deadlock between a re-consent and a token refresh is fixed. MCP clients still cannot finish signing in: the authorize step ships in a later release, so leave the switch off until then.
- **Compatibility.** API keys are unchanged.
- **Plugins.** None.
- **Migration.** None.

## Next release: MCP sign-in token and revocation endpoints

- **What.** With the MCP sign-in switch on, `POST /oauth/token` exchanges an authorization code (PKCE S256) for an access and a refresh token and rotates refresh tokens, and `POST /oauth/revoke` (RFC 7009) disconnects a client. Both are rate limited per address. A refresh checks the person's current role first, and connecting, disconnecting and a reused refresh token are written to the audit log. Expired sign-in rows are removed by the daily retention purge. MCP clients still cannot finish signing in: the authorize step ships in a later release, so leave the switch off until then.
- **Compatibility.** API keys are unchanged. The admin address `/oauth` set with `HATAMOTO_ADMIN_PATH` is refused at boot, because core serves `/oauth/`; an `/oauth` address stored by `hatamoto admin-url set` only logs a warning. Choose another address before upgrading. With no `PUBLIC_BASE_URL`, Settings > Integrations > Connected apps now says that sign-in needs it.
- **Plugins.** None.
- **Migration.** None.

## Next release: MCP sign-in switch, discovery and client registration

- **What.** Settings > Integrations > Connected apps has the owner switch "Let people connect MCP clients by signing in". It is off by default. While it is on, `/.well-known/oauth-protected-resource` (also at `/.well-known/oauth-protected-resource/mcp`) and `/.well-known/oauth-authorization-server` describe the sign-in, `POST /oauth/register` registers public MCP clients (rate limited per address), and a 401 from `/mcp` points to the metadata. MCP clients cannot finish signing in yet: the authorize step ships in a later release, so leave the switch off until then. While it is off, these paths answer 404 and `/mcp` answers as before.
- **Compatibility.** API keys are unchanged. Static same-host web server configs now pass `/oauth/` to Hatamoto: regenerate them from Settings > Hosting. Sites behind the site-access password let `/oauth/register`, `/oauth/token` and `/oauth/revoke` through.
- **Plugins.** A plugin that declares a `request.redirect` path, a `page_paths` entry or a `page_path_prefixes` entry under `/oauth/` is now refused at load and install; core serves `/oauth/`. A compiled module may still mount `/oauth/<name>/`, except `register`, `token`, `revoke` and `authorize`.
- **Migration.** Adds `hatamoto_site_config.mcp_oauth_enabled` (boolean, default false). **Rollback floor:** unchanged; the previous release ignores the column.

## Next release: groundwork for MCP sign-in (grant tokens at /mcp)

- **What.** `/mcp` can verify sign-in access tokens once the owner switch exists (a later release). Until then nothing changes: grant tokens are refused and the 401 is the same. Removing a person, ending their access, "sign out everywhere", second-factor removal and new recovery codes also end their MCP connections.
- **Compatibility.** The new actor kind `audit.KindGrant` (`"grant"`) reaches audit sinks; its `KeyID` is the connection's id. `agentpolicy.Request` gains `Subject` (`SubjectKey`, `SubjectGrant`); for a connection `KeyName` is `mcp-grant:<grant id>`, and a change held only by the policy has that requester.
- **Plugins.** Sinks that switch on `ActorKind` should handle `grant`. A policy that reads `KeyName` should read `Subject` too.
- **Migration.** None (the tables shipped earlier). **Rollback floor:** unchanged.

## Next release: Answers page makes a draft with better wording from a rewrite plugin

- **What.** For a page with a skipped sentence, the Answers page detail shows what a draft would do. With no rewrite plugin installed it says so. With one, **Make a draft** sends the skipped sentences that can be changed in place (at most 20) and the locale to that plugin, and stages the better wording as a suggested edit; **Review the draft** opens it on the plugin's changeset page. Nothing is published until you approve it, and an undecided suggestion is deleted after 72 hours. Only a viewer with `plugin.changeset.review` sees the button. A press is refused while a suggestion for the page is open.
- **Compatibility.** SDK 0.37.0 adds the `answers.rewrite` filter, permission and `rewrite_provider` manifest field, additive; existing plugins are unaffected.
- **Plugins.** `^0.37` for a plugin that offers rewrites. See [answers.rewrite](site/plugins/hooks-and-events.md#answers-rewrite).
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: API keys install and activate themes over REST

- **What.** `write:themes` now also unlocks `POST /api/v1/themes/upload` (a raw signed `.hmp`, `application/octet-stream`), `POST /api/v1/themes/install` (`{"name": "<theme>"}` from the registry) and `POST /api/v1/themes/{name}/activate`, with the same signature and confirmation rules as the admin. A replace that needs confirmation answers 409 until sent again with `?confirm=true`; an activation that would lose section types answers 409 until sent with `{"force":true}`. Changes are audited as the key, with `via: api`. In `PUT /api/v1/themes/{name}/settings` a `null` value now removes the stored value.
- **Compatibility.** Owner-created `*` keys gain theme install and activate. Keys created by an editor do not. Package audit rows made over REST now carry the key id; admin and command-line rows are unchanged.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: API keys read and change theme settings over REST

- **What.** New owner-only scope `write:themes`: `GET /api/v1/themes/` lists the installed themes, and `GET` and `PUT /api/v1/themes/{name}/settings` read and change a theme's setting values. `PUT` merges the sent keys and validates them against the theme's settings schema; saves made with a key are audited as the key.
- **Compatibility.** Owner-created `*` keys gain theme listing and theme settings over REST. Keys created by an editor do not, including `*`. Sessions and the admin behave as before.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged. An older release rejects `write:themes` as an unknown scope when a key is created or changed.

## Next release: API keys change tracking and site access over REST

- **What.** `write:settings` now also unlocks `GET` and `PUT /api/v1/settings/tracking` and `GET` and `PUT /api/v1/settings/site-access`, with the same checks as the admin pages. `PUT` merges over the stored values. The site access password is write-only: responses carry `has_password` and never the password or its hash. Saves made with a key are audited as the key. REST `PATCH /api/v1/settings/site` now trims `custom_domain` and `notification_email`, and the notification email must be one address (no `,` or `;`) on both the admin form and REST.
- **Compatibility.** Owner-created `write:settings` and `*` keys gain tracking and site access, which includes adding tracking scripts to every public page and closing the site to visitors. Keys created by an editor do not. Sessions behave as before. A comma list already stored as the notification email stays until the next save.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: API keys change site settings over REST

- **What.** New owner-only scope `write:settings`: a key can read and change the site settings (`GET` and `PATCH /api/v1/settings/site/`, including `favicon_url`) and the theme design tokens (`GET` and `PUT /api/v1/settings/site/theme`). There is no read-only settings scope. Settings saves made with a key are audited as the key.
- **Compatibility.** Owner-created `*` keys gain site-settings read and change over REST, including the domain and the notification email. Keys created by an editor do not, including `*`. Sessions behave as before.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged. An older release rejects `write:settings` as an unknown scope when a key is created or changed.

## Next release: API keys manage forms over REST

- **What.** New owner-only scope `write:forms`: a key can create, update (including notification settings) and delete forms over REST (`POST /api/v1/forms/`, `PUT` and `DELETE /api/v1/forms/{id}`). It also lists and reads forms (`GET /api/v1/forms/`, `/{id}`). It does not grant `read:forms`, so a `write:forms` key cannot list or open stored submissions over the API. It can still change where future submissions go (notify email, Bcc), stop storing them or shorten retention, and deleting a form deletes its submissions, so give it only to programs you trust with your form data.
- **Compatibility.** Owner-created `*` keys gain form create, update and delete over REST. Keys created by an editor do not, including `*`. Deleting a form also deletes its submissions. Sessions behave as before.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged. An older release rejects `write:forms` as an unknown scope when a key is created or changed.

## Next release: API keys manage terms and read schemas over REST

- **What.** A key with `write:terms` can now create, update and delete terms over REST (`POST /api/v1/terms/`, `PUT` and `DELETE /api/v1/terms/{id}`). Listing terms (`GET /api/v1/terms/`) works with `read:entities` or `write:terms`, and `GET /api/v1/schemas/` and `/{id}` work with `read:entities`. A `write:terms` key can now also list terms, including MCP `terms_list`.
- **Compatibility.** Existing `read:entities`, `write:entities` and `*` keys can list terms and read schemas over REST. Owner-created `write:terms` and `*` keys gain term writes over REST. Sessions behave as before: editors still cannot use `/api/v1/terms` or `/api/v1/schemas`.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: API keys manage menus over REST

- **What.** A key with `write:menus` can now create, update and delete menus and their items over REST (`POST /api/v1/menus/`, `PUT` and `DELETE /api/v1/menus/{id}`, the item routes under `/api/v1/menus/{id}/items`). The new `PUT /api/v1/menus/{id}/items` replaces every item of a menu in one call, with the same checks and `warnings` as MCP `menus_update`. MCP gains `menus_create`. A key with `write:menus` or `write:redirects` can now also list menus or redirects.
- **Compatibility.** Existing keys with `write:menus`, `write:redirects` or `*` gain these routes and lists; keys with `read:entities` or `write:entities` can list menus over REST. Sessions behave as before, and the new route also works for editor sessions.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: API keys manage redirects over REST

- **What.** A key with `write:redirects` can now create, update and delete redirects over REST (`POST /api/v1/redirects/`, `PUT` and `DELETE /api/v1/redirects/{id}`). Listing redirects and the explain route (`GET /api/v1/redirects/`, `GET /api/v1/redirects/explain`) work with `read:entities`.
- **Compatibility.** Existing keys with `write:redirects` or `*` can now manage redirects over REST, and keys with `read:entities` or `write:entities` can list them; sessions behave as before.
- **Plugins.** None.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: images get 1600 and 2400 px copies

- **What.** An image wider than 1024 px now also gets resized copies at 1600 and 2400 px, each made only when the original is larger, with WebP and AVIF copies where those are smaller. `srcset` and `<picture>` list them, so wide and high-density screens stop loading the original.
- **Compatibility.** Existing images keep their copies and render as before until an owner presses **Rebuild copies** on the **Image formats** card in Media. Large uploads take longer and use more disk, more so with AVIF on.
- **Plugins.** Private-file link sizes stay thumbnail, medium, large and original.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: pages print default robots, share title and share image

- **What.** A page with no SEO fields now prints a robots meta (`index,follow,max-image-preview:large`), an `og:title` and `twitter:title` equal to its `<title>` (site name included), and an `og:image` and `twitter:image` from the site logo when the logo is not an SVG. The logo keeps the summary card.
- **Compatibility.** Every public page changes on upgrade: a robots tag appears, `og:title` and `twitter:title` gain the site name, and pages without a share image show the site logo. An entry's own values and saved Settings > SEO values still win.
- **Plugins.** A `render.head` tag with `name` `robots` replaces the default robots meta, and one with `property` `og:image` (or `name` `twitter:image`) replaces the logo share image. Robots and image values set on an entry or in Settings are not replaced.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the upload size limits are a setting

- **What.** **Settings > Media** sets the largest file for documents and images and for audio and video. Unset, `MEDIA_MAX_SIZE_MB` allows up to 100 MB and the default is 50 MB; a `MEDIA_MAX_SIZE_MB` you set is both the maximum and the default. `MEDIA_MAX_AV_MB` stays the audio and video maximum (300 MB). Audio and video are never limited below the document limit in force.
- **Compatibility.** An install without `MEDIA_MAX_SIZE_MB` goes from 10 MB to 50 MB for documents and images. A custom reverse proxy with a lower request body limit (nginx `client_max_body_size`, Apache `LimitRequestBody`) must be raised to match, or uploads over its limit fail at the proxy. The installer's own proxy config already allows it.
- **Migration.** Adds the settings columns. **Rollback floor:** unchanged. An older binary ignores the saved limits.

## Next release: a WordPress re-import leaves what you deleted deleted

- **What.** A re-import used to create again every page, post, custom post type and redirect you had deleted in Hatamoto since the last import. It now leaves them deleted and lists them in the report (`kept_deleted`). `--restore-deleted` (in the wizard: **Bring back items I deleted**) brings them back. A redirect you kept for a deleted page stays as you set it. Forms are still created again.
- **Compatibility.** A script that relied on a re-run restoring a deleted page now needs `--restore-deleted`. A stored import job reads back with the switch off.
- **Migration.** None. **Rollback floor:** unchanged. An older binary ignores the new option and creates deleted items again.

## Next release: the email log keeps no form or private mail bodies

- **What.** The email log no longer stores the body of a form notification, a form forward or a form confirmation: those mails hold what a visitor typed. A form confirmation also keeps only a masked address (`a***@e***.com`). A form notification whose subject is built from `{{field}}` tokens is logged with the tokens unfilled. A plugin can send `private: true` with `mail.send` (SDK 0.36.0, `sdk.MailSendArgs.Private`); the log then keeps no body and masks the recipients and any address in an error, and the entry still shows the time, the plugin, the status and the subject. The entry page says why a body is missing. The first daily purge after the upgrade clears form bodies and masks confirmation addresses in old rows. Older plugin mails age out with the body and entry periods. See [Set up email](site/operate/email.md#the-email-log).
- **Compatibility.** Form mails have no **Resend** in the email log; the submission is still in the admin and Forward still works. SDK 0.36.0 adds the `private` member of `mail.send`: a plugin that sends it declares `^0.36`, and an older host refuses it. Existing plugins are unaffected.
- **Migration.** None. **Rollback floor:** unchanged. An older binary ignores the cleaned rows.

## Next release: no empty cells in galleries with WebP pictures

- **What.** In a gallery whose pictures have WebP or AVIF copies, every second cell stayed empty (two of three with both). `<picture>` has no box of its own, so its `<source>` elements were counted as items of the grid. They are hidden now; browsers still pick the best format.
- **Compatibility.** CSS only. Galleries with WebP or AVIF copies show their pictures side by side without gaps.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: names from the Elementor editor no longer show on the page

- **What.** Text of an Elementor widget the importer has no block for is kept. With it came names only an editor sees ("Slide #1", "Image Carousel"), default texts of post lists ("Load More", "No more posts to show") and settings of add-ons ("I am a tooltip", a font name). These are left out now. A button label the owner wrote is kept.
- **Compatibility.** New imports from an export file only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: saved Elementor templates come across with the pages that show them

- **What.** Elementor pages often show a saved template (a call to action, a contact strip) through a shortcode, a Template widget or a global widget, and hold only its number. An import from an export file printed the shortcode, `[elementor-template id="12"]`, as text and left the content out. The template's content now goes into the page, with its pictures, links and forms; a form in a template is imported once, however many pages show it. Other shortcodes in a Shortcode widget are left out as they are in a page body, and the shortcode of an imported form shows that form.
- **Compatibility.** Imports from an export file only; a live site already sends the template's content. The report says how many templates were missing from the file.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: pictures of Elementor carousels and galleries come across

- **What.** An Elementor image carousel or Pro gallery lost all its pictures on import from an export file; only the widget's name was left, as text. The pictures now come in as a gallery with the widget's columns per screen, up to six. A slideshow of one picture at a time becomes small pictures in a row.
- **Compatibility.** New imports from an export file only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor's newer elements, nested accordions and nested tabs come across

- **What.** Elementor 4 saves headings, paragraphs, buttons, images and boxes in a new format, and its current accordion and tabs keep each panel's content in child boxes. The importer knew neither: the new elements were dropped and an accordion became a list of titles with its content loose below. Both now become the matching builder blocks. File and link addresses kept in unknown widgets are no longer printed on the page as text.
- **Compatibility.** New imports only. The older elements import as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor titles no longer show `&amp;`

- **What.** Elementor stores some titles and labels with HTML entities. They were copied as they are into blocks that hold plain text, so visitors saw `Oil &amp; Gas`. Headings, buttons, icon lists, accordion and tab titles, counters, testimonials and card descriptions are now decoded.
- **Compatibility.** New imports only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: an Elementor page no longer comes in empty because of one flag

- **What.** Elementor marks nested sections with `isInner`. Most sites store it as true or false, some as the text `"1"`. The importer read it as a boolean only, so reading the page's data failed and the page lost its layout. The flag is now read in any form.
- **Compatibility.** Only pages that failed to read before change.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Elementor blocks hidden on a device stay hidden, and rows fit on phones

- **What.** Elementor can hide a block on desktop, tablet or phone. The importer ignored that, so pages with a desktop and a phone version of a block showed both. The setting now becomes the builder's own display per device, from an export file and from a live site. Rows of boxes also stack on phones as they do in Elementor, take their direction and wrapping per device, and images in a row can get narrower. Fixes #823.
- **Compatibility.** New imports only. A block hidden on every device is left out of the page.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Divi headers and footers become layout parts

- **What.** A header or footer made in Divi's Theme Builder is saved as a layout part when the site is imported from an export file. It is not switched on: choose it under Theme > Layout parts. Divi's menu module becomes the menu element.
- **Compatibility.** Needs a theme with layout parts; the built-in default theme has none. A live import cannot read these layouts and says so. A part saved by an earlier import is left alone.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Divi maps and blog lists are imported

- **What.** A Divi map becomes a map element for its address, with the text of its pins under it. A blog module becomes a list of the latest posts with title, excerpt and link, as many as it showed.
- **Compatibility.** A blog module limited to chosen categories or another content type is still listed as having no match: its categories are numbers of the old site.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Divi 5 sites can be imported

- **What.** Divi 5 stores a layout as blocks whose text, images and links sit in block comments. The WordPress import dropped the comments, so a page read from an export file came out empty. Such pages now become builder pages and posts clean HTML, like those of Divi 4.
- **Compatibility.** Sites on Divi 4 import as before. Colours set as Divi global variables are not read; text on a dark background that came across is made light.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a Divi button in a post is imported once

- **What.** Each Divi button in a post or another type without the builder came across twice in a WordPress import.
- **Compatibility.** Only the plain body of Divi posts changes; builder pages had each button once.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: more Divi modules import with their figures, images and links

- **What.** Bar and circle counters become figures with their percentage, a countdown keeps its date, team members their photo and profile links, slides their image and button, social icons become links, an audio module links its file, a testimonial keeps its photo, and a contact form its title. Before, only their loose text came across.
- **Compatibility.** These modules are no longer listed as having no match. Slides stand one under the other, without the slider.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Divi modules hidden on phones, tablets or desktop stay hidden there

- **What.** Divi sites often hold one section for phones and another for desktop. The WordPress import showed both everywhere. Sections, rows, columns and modules on builder pages are now hidden on the devices the owner chose.
- **Compatibility.** Hatamoto's phone and tablet widths apply (640 and 1024 px; Divi uses 767 and 980). Divi posts, which import as plain text, still show such modules on every device.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Divi's own records are no longer imported as pages

- **What.** An export file of a Divi site also holds Divi's library, its Theme Builder templates and its options. The WordPress import took them for content types: the footer of the old site became a public page at `/et_footer_layout/...`, listed in the sitemap. They are now left out, and the report says when a header, footer or page template made in the Theme Builder stays behind, from an export file and from a live site.
- **Compatibility.** Divi projects are still imported. Entries an earlier import created stay until they are deleted.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported Divi pages keep their spacing and light text

- **What.** Divi keeps its default spacing in its stylesheet, so a page whose owner never changed it came out of a WordPress import with none: text ran to the edge of the screen and sections touched. Sections now get Divi's padding, rows sit in a centred box at the site width, and modules have space between them. Modules with Divi's light text are white when their background came across (before, a banner was dark text on a dark background), and the image of a fullwidth header is imported.
- **Compatibility.** Only Divi pages imported from now on change, or on a re-sync. Padding set by the owner is kept. Light text is not applied where no background came across.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Divi pricing tables keep their prices

- **What.** A Divi pricing table lost its price, currency, period and subtitle in a WordPress import, and its features came across as loose lines starting with `+` and `-`. It now becomes a heading, the subtitle, the price line, a feature list (features the plan leaves out are struck through) and the button; two to six tables sit side by side.
- **Compatibility.** Only pages with Divi pricing tables change. They are no longer listed as modules without a match.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Divi code modules import in one piece

- **What.** Divi stores each line break of a code module as a placeholder that looks like a shortcode in a comment. The WordPress import read it as a module: a table or script with more than one line was cut at the first break, and a stray `-->` showed on the page. The placeholders are now turned back into line breaks first.
- **Compatibility.** Only Divi content holding these placeholders changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: modules switched off in Divi stay off after a WordPress import

- **What.** A section, row or module the owner had disabled in Divi (an old offer, a seasonal banner) is no longer imported. WordPress shows it to nobody, but the import put its text on the public page. This covers builder pages, plain bodies and contact forms.
- **Compatibility.** Only content with Divi's `disabled="on"` changes. Modules hidden on some devices only are imported as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: kit exports show where a live site is needed

- **What.** A kit export now puts a notice above each section (and one per page outside sections) that holds a form (other than search or comments) or an element marked `data-hm-needs-live`: "This works on a real Hatamoto site. Install it to try it." The search page is exported too, with a line saying search needs a live site. The new `data-hm-needs-live` attribute lets a theme template or partial, or a plugin template section, flag markup that has no form (widget-pack output cannot set it). See [Notices in kit exports](STATIC_EXPORT.md#notices-in-kit-exports).
- **Compatibility.** Normal pages, `hatamoto static export` and the theme gallery are unchanged. Only kit exports carry the notices.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: listing excerpts skip image captions

- **What.** A post without its own excerpt gets one from its body on listing cards. When the body opened with a captioned image, the card's excerpt started with the caption. The automatic excerpt now leaves out `<figcaption>` text and starts with the body text; a body whose only text is a caption still uses the caption. Fixes #835.
- **Compatibility.** Only the automatic excerpt of listing cards changes. An excerpt set on the post, feed summaries and other plain-text uses keep caption text as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: public demos keep their plugins and themes

- **What.** With `HATAMOTO_DEMO` on, the admin now refuses (403 with a message) installing, updating, enabling, disabling, granting or removing a plugin or theme, allowing developer packages, and applying a kit. Before, a visitor could install any first-party package from the registry or switch off and remove the demo's own plugins until the next reset. Opening and configuring the installed plugins and themes and switching the active theme still work. See [Demo mode](deploy/demo-mode.md).
- **Compatibility.** Public demos only; nothing changes with demo mode off. Seed scripts run with demo mode off, as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress front page replaces the untouched starter home page

- **What.** A WordPress import into an empty site no longer leaves the first-boot home page behind. Before, the WordPress front page was imported beside it: as `/home-2/` when its slug was `home` (the usual case), while "This site is up and running" stayed published at `/home/`. Now the front page takes over that page in place, when nobody has edited it (the same word-for-word check a kit uses, moved to `firstboot.IsUntouchedHome`) and it is still the page served at `/`. The report counts it as a new item.
- **Compatibility.** Only empty-site imports with a static front page change. An edited first-boot page, a site with its own content, or WordPress showing its latest posts on the front behave as before. The starter page's layout is removed in the takeover, so it is not kept in the page history; it is the stock page every install starts with.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: `hatamoto import --json` prints only JSON

- **What.** `hatamoto import wordpress --json` printed its progress lines (`[read] ...`, `[content] ...`) and the scan summary on standard output before the JSON report, so the output could not be piped to a JSON parser. The other `hatamoto import` commands printed their progress lines the same way. With `--json`, standard output now carries only the report, and the progress lines and the scan summary go to standard error.
- **Compatibility.** Only runs with `--json` change. A script that read the progress lines from standard output must read standard error instead. Without `--json` nothing changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the blog page comes across from a WordPress export file

- **What.** An import from a WXR export file turned the page WordPress shows the posts on (Settings, Reading, "Posts page") into an empty page, and the blog kept its default address. An import from the site's address already made that page's address the blog's. A file carries no settings, so a file import now asks the old site's public REST index for `page_for_posts` and `page_on_front` (no password needed). It uses the answer only when the file holds that page and the live page has the same slug.
- **Compatibility.** File imports only. One request to the old site's REST index (and one to that page) before the run, with a 10 second limit and one retry; when the old site does not answer, nothing changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the home page has one address

- **What.** The page served at `/` also answered at its own address (for example `/home`, or `/home-2` after a WordPress import), with 200 and a canonical pointing there, so search engines could find two copies of the home page. Its own address now answers with a 301 to `/`, as WordPress does for its front page (issue #812). Which page counts as the home page follows the sitemap's rule: the one chosen in **Settings > General > Homepage**, else the top-level page with the slug `home`, and on a multilingual site each other locale's `home`, which goes to that locale's home (`/fr/home` to `/fr/`).
- **Compatibility.** A link to the home page's own address keeps working through the redirect. A changeset preview still shows the page at its own address. When the site settings cannot be read, nothing is redirected.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the import report stops asking to recreate forms it imported

- **What.** The WordPress import's **Pages to review** came from the scan, which runs before the WPForms and Ninja Forms export files are added on the Options step and before forms are rebuilt from public pages. So a page whose form was imported and put back on the page was still listed with "form removed: WPForms (recreate it with Hatamoto forms)", and an owner who followed it built a duplicate. The other way round, a form that was imported but matched to no page showed as "Not placed" under **Forms** and nowhere in the report, while its page asked for a new form. The run now redoes the list with the forms it imported: a page whose form was put back is no longer listed, a page whose form was imported but not placed reads "form not placed: Ninja Forms form "Request a quote" was imported, put [form slug="request-a-quote"] here", and that form's line under **Forms** says it is on no page. Forms that could not be imported still read "form removed". The expected fidelity counts follow. `hatamoto import wordpress` prints the pages to review again after the run, as the run left them.
- **Compatibility.** Report wording and counts only; what is imported is unchanged. Reports of earlier runs are not rewritten. Elementor and Divi forms are placed by their builder layouts and are never called unplaced.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import reports forms of six more plugins, and any form it cannot name

- **What.** Forms built with Forminator, Everest Forms, MetForm (the Elementor add-on), MC4WP (Mailchimp for WordPress), the Kadence Blocks form block or the Spectra form block disappeared without a word. The scan and the report did not list the page, and the new page kept the form's labels, options, button text and even Spectra's "There has been some error while submitting the form" and Forminator's "Edit form" as loose text, with no form to send. An owner learned it when the enquiries stopped. These forms are now removed with their markup, shortcode or block, and the page is listed under **Pages to review** with "form removed: Forminator (recreate it with Hatamoto forms)"; the scan's Forms line names the plugins. A MetForm widget dropped from an Elementor layout counts as a lost form too. A form of any other plugin (a `<form>` that asks for at least one answer) is removed and reported as "another form plugin"; search forms, the password form of a protected post, and Elementor Pro and Divi forms, which other steps import, are left as before.
- **Compatibility.** Pages with such a form lose the loose form text they used to keep, and count as **Small losses** in the expected fidelity. The forms are still not converted. A re-sync applies it to pages an earlier import created.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: past Ninja Forms entries come across, and the report names entries left behind

- **What.** **Also import past entries** copied entries from Gravity Forms only. With the application password, the import now also copies the entries of each Ninja Forms form whose export file is added on the Options step: it reads them from the route of Ninja Forms' own submissions screen, keeps the time each was sent (Ninja Forms gives it in the site's time zone) and every answer of a field the form kept, including lists of ticked boxes. A re-run copies nothing twice. Before, the report said "Entries are only copied from Gravity Forms; Ninja Forms entries were not imported". When the import cannot read them (no application password, a WXR file, or an export without a form id) the report says what would bring them. Entries of forms the import does not convert (Fluent Forms, Formidable and the like) stay behind, and an owner who asked for past entries is now told so ("Past entries of Fluent Forms and Formidable forms were not copied: these forms are not imported. Keep a copy of the entries from WordPress before you switch"); before, nothing was said.
- **Compatibility.** Additive. Entries are copied only when the owner switches on **Also import past entries**. Ninja Forms entries in a WXR file name their fields by number only, which the export file does not carry, so they are not copied from there.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported forms keep a lone choice's words, and tidy subjects and messages

- **What.** Three details of forms imported from WordPress. A checkbox field with a single choice became one box labelled with the field's label, so WPForms' "Newsletter" with its one choice "Send me seasonal garden tips" turned into a box that only said "Newsletter". Such a field now keeps its one choice under its label, from WPForms, Gravity Forms, Contact Form 7 and Elementor exports and from forms rebuilt from a page; a choice that only repeats the label, or a field without a label, is still one yes/no box (named after the choice when there is no label). Second, placeholders the import cannot carry were removed and left their punctuation behind: Contact Form 7's stock subject `[_site_title] "[your-subject]"` became the subject `""` on every notification, WPForms' "New entry from {name} ({email})" kept "()", and Ninja Forms' "Thanks {field:your_name}, we will..." showed "Thanks , we will...". Empty quotes and brackets, a space or comma before the end of a sentence, and separators at either end are now cleaned, and a subject with no words left gets the default. Third, the one-pixel image WPForms adds after its form block (`<img class="wpforms-pix-trigger">`, with only inline data) stayed in the page as an empty image; an image whose only source was inline data is now left out.
- **Compatibility.** A form rebuilt from a page with one required box under a different label keeps it as a required choice instead of a consent box. Forms imported earlier are not changed; a re-sync keeps an already imported form as it is.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: `hatamoto import wordpress` takes form export files

- **What.** The wizard's Options step takes WPForms, Ninja Forms and Gravity Forms export files, an **Also import past entries** switch and a switch to leave forms out, but the command had none of them, so an import from the command line could not bring WPForms or Ninja Forms forms across in full. It now has `--form-file FILE` (repeat it for each file, up to 8 of 1 MiB), `--form-entries` and `--no-forms`. Each form file is read before the import starts, and a file that is not a form export stops the command with its name. The scan summary also says "1 form shortcode is replaced" instead of "1 form shortcodes are replaced".
- **Compatibility.** Additive. Without the new flags the command behaves as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: form plugin settings and entries no longer become pages

- **What.** Form plugins keep their forms, settings and entries as WordPress posts, and the import treated them as content. From an "All content" export the scan offered `nf_sub`, `frm_form_actions`, `frm_styles`, `mc4wp-form` and `metform-form` as content types, switched on, and the import published them: one empty published item per Ninja Forms entry, a page "Email Notification" holding Formidable's notification settings as text, Formidable's style settings, and the MC4WP and MetForm form definitions. Over the site's address an Everest Forms form became a page at `/everest-form/contact-form/` in its own content type and sitemap. These post types (Ninja Forms entries, Formidable actions and styles, Everest Forms, Forminator, MetForm forms and entries, MC4WP and Kadence Blocks forms) are now left out like the WPForms and Contact Form 7 ones, and the warnings say how many form entries in a file were left out.
- **Compatibility.** Content types, pages and sitemap entries made from them by an earlier import stay until you delete them; a re-sync does not remove them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a form's own success message on its form page

- **What.** A form sent from its own page (`/f/{slug}`), or from any page of the built-in theme that enhances the form, always ended with "Thank you, your message has been sent.", whatever success message the form had under **Settings**. A form imported from WordPress lost the wording the owner had written there ("Thanks, we will send your quote within two business days."). The theme script now shows the message the server returns for the form, the one its **Settings** tab holds, and keeps the old sentence only when the answer has none. The form widget already did this.
- **Compatibility.** Visitors see each form's own success message. Forms whose message was never changed show the default every new form gets ("Thank you for your submission!") instead of the theme's fixed sentence. `hm.js` grows by 6 bytes gzipped (6106 of the 6109 the budget allows).
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: `hatamoto import wordpress --seo-file`

- **What.** The command takes the SEO plugin's settings export with `--seo-file FILE`, the same file the wizard's **Plugin settings file** field takes (a Rank Math settings `.json`, a Yoast export or a TSF settings `.json`, up to 1 MiB). Its templates, noindex switches, social and organization values are imported as they are from the wizard. Before, the command had no way to read the file, so a command-line import lost everything only that file carries.
- **Compatibility.** Additive. The file is read before anything else starts, and an unreadable or unsupported file stops the command with a message. It is ignored with `--scan-only` and is not stored with the run, so `--resume` needs it again.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import sets the organization logo and share image

- **What.** The organization logo and the default share image of an SEO plugin (Yoast, Rank Math, TSF, or the old site's head) are usually files in the old site's media library. The import listed both under **Not mapped** as "upload it" although the media step had just imported the same files, so the new site's organization graph had no logo and pages without an image of their own had no share image. They are now set from the imported copies once the media step has run: the share image in **Settings > SEO**, the logo in the site settings when the site has no logo yet.
- **Compatibility.** Imports into an empty site get the two values; a site that already has a logo keeps it. A site with content only lists them under **Would change**, like every SEO setting. With files switched off they are still listed under **Not mapped**, now with the reason. No other file is downloaded: the media step already holds them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import keeps nofollow and the robots defaults

- **What.** A page set to "nofollow" in the SEO plugin lost it on import: Rank Math's "nofollow, noindex" became "noindex,follow". The import now reads nofollow from the page head (when a page carries several robots tags, for example from a second SEO plugin left active, the strictest counts), from Yoast's REST field, and from the post meta of Yoast, Rank Math, SEOPress and The SEO Framework, and stores it as the page's robots value, the SEO panel's **Do not follow links**. The live read also takes `max-image-preview` and `max-snippet` from the old home page's robots tag into **Settings > SEO** robots defaults: Yoast, Rank Math and All in One SEO print `max-image-preview:large, max-snippet:-1` on every indexed page, and without it search engines may show only a small image preview.
- **Compatibility.** Imports into an empty site now print `index,max-snippet:-1,max-image-preview:large` on indexed pages when the old site did; a site with content gets the two values as **Would change** rows. Not read from a site that discourages search engines. `max-video-preview` has no Hatamoto setting and is not carried.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: "Not mapped" lists only what the owner changed

- **What.** The WordPress import's **Not mapped** list (SEO settings card of the report) showed options of a fresh Rank Math or Yoast install as if something was lost: "Local SEO" for Rank Math's install defaults, "Redirections" although the redirect rules were imported, "IndexNow key" for Yoast's default switch, and "Noindex on date archives" for both. Local SEO is now listed only when a value differs from Rank Math's default. Noindex on date archives and 404 pages, the IndexNow key and the redirection module's defaults are not listed, because the new site needs nothing for them.
- **Compatibility.** Report text only; what is imported is unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the import report says the organization name became the site name

- **What.** When the SEO plugin holds an organization name ("Example Garden Care Pty Ltd"), the WordPress import makes it the site name, which page titles and the site graph use, in place of the WordPress title ("Example Garden Care"). The report's SEO settings card only showed "Organization name: Example Garden Care Pty Ltd", so the owner could not tell that every page title would now end with it. The row is now labelled "Site name (from the organization name)" and reads `Example Garden Care Pty Ltd (was "Example Garden Care"; page titles end with it)`; on a site with content the **Would change** row has the same label. The site name is changed under Settings > General.
- **Compatibility.** Report text only (wizard and `hatamoto import wordpress`); what is imported is unchanged. The row key stays `kg.name`.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported category archives stay in the sitemap

- **What.** Rank Math, Yoast and SEOPress list category archives in their sitemaps. After a WordPress import the new site served them at the same addresses, but its taxonomy sitemaps are off by default, so the archives dropped out of the sitemap. When the live read finds term archives in the old sitemap, the import now turns **Taxonomy sitemaps** on, and the report lists it as an applied SEO setting.
- **Compatibility.** Imports into an empty site with the live read on. A site with content gets a **Would change** row instead. Term archives that are noindex stay out of the taxonomy sitemaps as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import reads Slim SEO

- **What.** An import from the address of a site that runs Slim SEO (free) brought none of its per-page values across: every SEO title, meta description, canonical address and noindex was lost, so a noindex page became indexable, and the scan listed `slim-seo` under unsupported plugins. Slim SEO is now detected from its REST namespace and read from each published page's head, like Rank Math, SEOPress and All in One SEO, and the scan names it "Slim SEO".
- **Compatibility.** Imports over REST only. Slim SEO's own settings (title templates and the like) and its redirection module are not read; the module still shows under unsupported plugins. An export-file (WXR) import does not read Slim SEO's post meta.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: old WordPress plain links reach their pages

- **What.** A WordPress site on plain permalinks links its posts as `/?p=12` and its pages as `/?page_id=7`. A redirect rule matches the path only, so after the move every such address showed the home page, including the ones search engines and other sites link to. The site now answers `/` with `?p=` or `?page_id=` with a 301 to the page a WordPress import made from that post or page, found by the WordPress id in the import's id map. The scan, report and docs say so, and the URL audit passes those addresses.
- **Compatibility.** Only requests for `/` that carry `p` or `page_id` with a number change, and only when a WordPress import recorded that id for a published entity (two imported WordPress sites that both had the id: no redirect). Other WordPress query addresses (`?cat=`, `?tag=`, `?m=`) still show the home page.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import tells the truth about plain-permalink sites

- **What.** On a WordPress site with plain permalinks (`?p=12`, `?page_id=7`), every old address now shows the home page after the move, because a redirect matches the address without its query. The import said the opposite. The scan read "Cannot be a pattern: posts keep this site's pattern and every old address gets a 301 redirect", the report read "None were needed: the old addresses are served as they are", and the URL audit checked "0 old addresses" and passed. Now the scan's **Addresses** card and a warning say that the `?p=` and `?page_id=` addresses cannot be forwarded and will show the home page, and the report says why no redirect was made. The audit reads WordPress's own sitemap on plain permalinks (`?sitemap=index`), and fails an old address that names its page in the query (`?p=`, `?page_id=`, `?cat=`, `?tag=`, `?author=` and the like) when it answers 200 with another page. Over the site's address, a site without any sitemap is now audited from the links of the published items, as the scan already said and an export-file import already did. The sitemap is also read from the site address WordPress reports, so a site whose WordPress lives in its own directory (`https://example.com/wp`) is audited when the owner types that address.
- **Compatibility.** Report and audit only: what is imported is unchanged. A plain-permalink site, or one without a sitemap, now shows failures in the audit and makes `hatamoto import wordpress` exit non-zero, where it passed with nothing checked.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: WordPress posts titled in other scripts, or with very long titles, are imported

- **What.** A WordPress import failed every page or post whose slug was in another script, such as a Chinese, Cyrillic, Greek or Arabic title ("slug is empty"), and every one whose title was longer than 255 characters (a raw "value too long for type character varying(255)" database error). Their content was not imported and their old address answered 404. A Hatamoto slug holds only a to z, 0 to 9 and hyphens, so such an item now takes its type and WordPress id as its slug (`post-54`, `page-7`), and its old address gets a 301 like any other that moved. A title longer than 255 characters is shortened to 255, and a warning names the item. A category or tag whose name has no Latin letter got a slug such as `author-fede1630`; it now starts with its kind (`tag-fede1630`).
- **Compatibility.** Only items that failed before, and terms with names in other scripts, change. A re-sync renames such a term's slug once; its old archive address forwards to the new one.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: pages in other languages of a Polylang (free) site stay off the public site

- **What.** The free Polylang plugin lists its languages over the REST API but sends no language with a page or post and ignores the `lang` filter. An import from the site's address therefore tagged every item as the site language: on a test site with English and a second language, the second language's pages and posts were published next to the English ones, each with a 301 from its language-prefixed address, and the scan warned "no item language was found". The import now reads the language from the item's address, which Polylang puts in the first directory (`/fr/a-propos/`) or in `?lang=fr`, so those items are tagged with that language and stay off the public site until that locale is public, as the guide describes. The scan's **Languages** line, which still read "only the default language is imported, a Hatamoto site has one language", now says that every language is imported and tagged and that only the site language is public until the others are added under Settings > Locales.
- **Compatibility.** Imports over REST from sites with the free Polylang plugin. Sites whose REST API sends a language with each item (WPML, Polylang Pro) are unchanged, and so are export-file imports.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: WordPress category permalinks no longer file every post under one category

- **What.** On a WordPress site with the permalink structure `/%category%/%postname%/`, the import read the commonest first segment of the post addresses as a fixed prefix. The scan showed "WordPress permalinks `/general/%postname%/`, as a URL pattern `/general/{slug}`", and every post moved under it: a News post at `/news/we-moved/` became `/general/we-moved/`, with a redirect, and later posts were filed there too. The import now reads a segment run that is one of the post's categories as `%category%`, and one that is its author as `%author%`, when the posts do not share one prefix. Those structures cannot be URL patterns, so, as the reference already said, posts keep this site's pattern and every old address gets a 301, and the scan says so. A site that files every post under one category keeps that prefix, as before, so its addresses stay the same.
- **Compatibility.** Empty-site imports of sites with category or author permalinks get this site's post pattern (`/blog/{slug}` on a new install) instead of a category's name as the prefix. A re-sync of an earlier import keeps the pattern that import set.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a WordPress that lived in a directory moves to the root as a whole

- **What.** For a WordPress site at an address with a directory, such as `https://example.com/wp/`, the import read `wp` as a fixed part of the permalink structure. Posts kept the pattern `/wp/{slug}` and the posts page `/wp/journal`, while pages, categories and tags moved to the root with a redirect, and the old home page `/wp/` answered 404. The structure, the posts page and custom type addresses are now read relative to the site address, so posts follow the pages to the root (`/wp/hello/` forwards to `/hello/`), and the old home page forwards to `/`.
- **Compatibility.** Only sites whose WordPress address has a path change. A re-sync of an earlier import keeps the post pattern that import set, and now adds the redirect for the old home page.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan says when a security plugin blocks it

- **What.** A WordPress site whose security plugin guards the REST API failed the scan with a message that pointed the owner the wrong way. With Disable REST API set to refuse visitors, or All-In-One Security's "Disallow unauthorized REST requests" on, the scan read "the site does not answer on its WordPress REST API (GET .../wp-json/: HTTP 401 {"code":"rest_cannot_access",...}): is the URL right and the REST API enabled?". With Solid Security's restricted REST access it showed the raw request: "reading post: GET .../wp/v2/posts?page=1&per_page=100: HTTP 401 {...}". A 401 or 403 from the REST API now reads "WordPress refused to show its content to the import (HTTP 401): a security plugin or a host setting lets only signed-in users read the REST API. WordPress said: "...". Fill in your WordPress username and an application password, and scan again. Or import an export file instead", and with an application password that is refused anyway it names the All-In-One Security setting to switch off during the import. A wrong password keeps the existing message.
- **Compatibility.** Scan error wording only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: an export file no longer brings WordPress's internal terms across

- **What.** A WordPress export lists every term of the site, including the `wp_theme` term WordPress keeps for a block theme and the `language`, `term_language`, `post_translations` and `term_translations` terms of Polylang. An import from the file brought them across as term kinds of their own, with public archive pages such as `/wp_theme/twentytwentyone/` and `/language/de/`, and each Polylang translation group added the warning "taxonomy "term_translations" cannot be a Hatamoto term kind: its terms are not imported" to the report (14 lines for a site with five translations). They are now skipped, as an import from the site's address and the items of the file already skipped them.
- **Compatibility.** Imports from a file only. Terms of these kinds that an earlier import created stay until you delete them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan says when comments and custom fields stay behind

- **What.** An import from a WordPress site's address brings no comments and no Advanced Custom Fields values; an export file brings both. Neither the scan nor the report said so: a test site with 8 comments and ACF values on its custom type scanned as "100% import without changes", and both were missing after the move. The scan of a site's address now warns "8 published comments are not read over the site's address: to keep them, import an export file instead (in WordPress: Tools > Export > All content)", and the same for ACF, counting the items whose REST answer carries field values, or naming the plugin when it is active and the field groups are not shown in the REST API.
- **Compatibility.** Scan and report warnings only. The scan makes two more requests to the old site: one for the comment count, and, with an application password and no ACF values seen, one for the plugin list.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import wizard keeps your place

- **What.** Three screens of the WordPress import wizard lost the owner's place. A scan that failed was shown as **Step 5 of 6**, an import report with Source, Scan report, Options and Run ticked off; it now stays on **Step 1 of 6** with the reason and the address and username filled in, so the owner fixes what it names, types the application password again and scans again. Opening **Settings > Tools > WordPress import** after a scan showed an empty step 1 with only a row deep in **Earlier imports**; a note at the top now leads back to the waiting scan report, or to a scan or import still running. On **Import options**, a refused file made the page drop the other files picked in the same try, so after fixing a refused redirects file the import ran without the settings file, with no word on the page; every file is now checked before anything is refused, the page says at the top that a file was refused, and the settings and redirects files that were accepted are offered again behind a **Keep** switch. Form exports are not kept, and the page says to add them again.
- **Compatibility.** Admin screens only. A scan that failed no longer offers **Scan again** with the stored password: the owner types the application password again on the source step (the `/resume` route is unchanged). A kept settings or redirects file is held as parsed values in the server's memory for 30 minutes, for that run and user only; it is never stored and its content never goes back to the browser.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan names other plugins

- **What.** The scan report's **Other plugins** line (and `Unsupported plugins` in `hatamoto import wordpress --scan-only`) named every REST namespace nothing mapped, such as `astra/v1, bsf-core/v1, elementor-ai/v1, mcp, nps-survey/v1, zipwp/v1: not imported`. It now names the plugins whose content or features do not come across (`WooCommerce, The Events Calendar: not imported`), shows an unknown plugin by its REST name without the version (`acme-bookings`), and leaves out namespaces that hold no content: theme helpers, block and page builder helpers, design libraries, AI, onboarding, survey and admin tooling helpers. A form plugin already named on the **Forms** line is not listed twice.
- **Compatibility.** The `unsupported_plugins` list of the scan report (JSON) now holds these names instead of raw namespaces, and is empty when only helpers were found. Nothing else in the import changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import wizard says where each export file is, and takes what the plugins give

- **What.** The import options page said only "Rank Math .json, Yoast export or TSF .json" and "Redirection, Rank Math or Yoast Premium export", with no hint where an owner finds these files. Under each field a **Where to find** list now names the menu in WordPress for Rank Math, Yoast SEO, All in One SEO, SEOPress (whose menu is called SEO), Redirection and Rank Math's Redirections screen, and says that The SEO Framework has no settings export. The detected SEO plugin's menu path is shown next to **Detected plugin**. The wizard also takes what the plugins hand out: Yoast shows its export as text in a box, so a new **Or paste the settings text** box takes it directly, with no file to make. A Rank Math settings export carries the Redirections module's rules, and they are now imported from it when no redirects file is given, so a Rank Math owner uploads one file. Rank Math's Redirections screen exports only an `.htaccess` file, which was refused: its plain-path rules are now read, and the others are listed as skipped with their reason.
- **Compatibility.** Additive. Rank Math settings files given to earlier imports did not bring their redirections; a re-sync with the file brings them. When the old site's Redirection plugin rules are read over REST, they still win over the settings file's rules, and the report says so. The `--redirects-file` flag of `hatamoto import wordpress` takes the `.htaccess` file too.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: All in One SEO and SEOPress settings exports are read by the WordPress import

- **What.** The WordPress import wizard's **Plugin settings file** now takes the settings export of All in One SEO (**All in One SEO > Tools > Import/Export > Export Settings**) and of SEOPress (**SEOPress > Tools > Settings > Export**), the free versions of both. Before, the SEOPress file was refused, and the All in One SEO file was taken for a Rank Math file because both hold a "sitemap" section: the import accepted it and mapped nothing, with no message. Mapped like the other plugins: separator, home title, title and description templates per content type, title templates per taxonomy, author, date, search and not found titles, noindex per type, taxonomy and author archive, X handle and card type, Facebook page and app ID, default share image, site name and locale tags, verification codes, organization name and logo, and All in One SEO's robots.txt rules (allow and disallow). Their variables (All in One SEO smart tags such as `#post_title`, SEOPress `%%sitetitle%%`) become Hatamoto's; a tag with no equivalent is listed under **Not mapped**. A noindex or nofollow is only read where the owner changed the plugin's own default, and a module switched off in SEOPress is skipped. Licence keys and API keys in the files are never read.
- **Compatibility.** Additive. Rank Math, Yoast and The SEO Framework files are read as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import brings the menu a block theme shows

- **What.** A block theme (Twenty Twenty-Five and the other default themes since 2023) does not show the classic menus of **Appearance > Menus**: its header holds a Navigation block, and the links live in a navigation menu edited under **Appearance > Editor > Navigation**. The import read only the classic menus. A site on a block theme got, in its new header, a menu WordPress had stopped showing, and the real one was ignored without a word; a site that only ever had a block theme got no menu at all. The import now reads navigation menus over REST (`/wp/v2/navigation`, edit context) and from a WXR file: links, submenus, page lists (the published pages in WordPress's order, nested) and home links. Search boxes, social icons and other blocks that are not links are left out and named in the report's **Menus** table. Over REST the active theme decides: on a block theme the navigation of the header template part (the one it refers to, the links typed into it, or WordPress's own choice, the newest navigation menu) takes the header, and classic menus come across without a location ("not shown by the block theme"); on a classic theme navigation menus are not imported, with a warning when one was made by hand. An export file does not say which theme is active, so without classic menus the navigation menu is the header menu, and with both the one changed last takes the header and a warning names the two. WordPress's automatic page list never beats a classic menu somebody built.
- **Compatibility.** Imports of block theme sites now create one more menu and put a different one in the header. A re-sync of an earlier import moves the header to the navigation menu and leaves the classic menu without a location. Classic theme sites import as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Kadence buttons and SiteOrigin widgets survive a WordPress export-file import

- **What.** Kadence Blocks saves its buttons with no HTML (the block holds only its settings: text, link, new tab), and SiteOrigin Page Builder keeps every widget that is not plain text in the page body as a `[siteorigin_widget]` shortcode holding the widget's settings. An import from a WXR file stripped both, so a page lost its buttons and images, and the report only said "shortcodes removed: siteorigin_widget". The import now rebuilds them from their settings: Kadence buttons become buttons (new tab and nofollow kept), and SiteOrigin buttons, images (from the media library or the URL, with caption and link), headlines, calls to action, YouTube and Vimeo videos and custom HTML become their HTML. SiteOrigin widgets are read from the page's own layout (the `panels_data` meta) and, without it, from the shortcode, whose JSON SiteOrigin stores without its backslashes. A SiteOrigin link to a post ("post: 24") points at the imported page. Each rebuilt page says so in **Pages to review** ("rebuilt from their saved settings, check the look: Kadence button x3"), and what cannot be rebuilt is named ("missing from the export file, add again by hand: Kadence countdown, SiteOrigin Google map widget").
- **Compatibility.** File imports of Kadence and SiteOrigin pages gain buttons, images and headings they lost before; a re-sync of an earlier file import adds them. Imports over REST are unchanged: they read the rendered page.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported Elementor pages line up with the header and keep their alignment

- **What.** Elementor boxes the content of a section or container at the site width unless it is set to full width, and aligns headings, text and buttons by widget settings. The page layouts an import made kept neither, so every imported Elementor page ran from one window edge to the other and its centred headings, text and buttons sat on the left; over REST a row of containers was also stacked. Boxed top-level sections and containers now get the theme's container width, centring and gutter (with a background, the background still spans the window and an inner box holds the content); heading and text alignment and button alignment come across per device; a paragraph centred with an inline style (Elementor's text widget or the classic editor) gets the `has-text-align-*` class the theme styles. Over REST the import reads each Elementor page's own stylesheet for the direction of its containers and the alignment of its headings and text.
- **Compatibility.** Elementor pages imported or re-synced from now on look closer to the old site. An import over REST makes one extra request per Elementor page (its stylesheet, at most 1 MiB). Full-width sections are unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: WordPress cover, media and text, and button layouts look as they did

- **What.** Pages moved from the WordPress block editor kept the classes of their blocks, but the default theme had no styles for several of them. A cover lost its dark tint, so white text sat on the bare photo; a Media & Text block was stacked, image above text, on every screen; centred or right-aligned buttons, and rows and stacks of blocks, came out on the left and stacked. The theme's WordPress styles (`wp-compat.css`) now draw the cover tint at the strength the block names (black at half strength by default), lay Media & Text out side by side (media on the right when chosen, stacked on phones when the block says so), and honour `is-layout-flex`, `is-vertical`, `is-nowrap` and the `is-content-justification-*` classes. WordPress writes those layout classes only when it renders a page, so an import from an export file now adds them from each Buttons and Group block's settings, as the site's own pages had them.
- **Compatibility.** Pages that carry these WordPress classes (imported or pasted) change their look; the theme stylesheet gets a new cache-busting name. Custom colours and sizes picked for one block are inline styles, which page text does not keep: they are still not shown, and the not-imported guide now says so.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: links in imported builder pages end in the trailing slash

- **What.** With the trailing slash on (as a WordPress import turns it on for permalinks that end in /), the links an import wrote into Elementor and Divi layouts pointed at `/contact`, which answers with a redirect to `/contact/`, while the same links in a normal page body show the slash form. A page body's internal links are resolved when the page is rendered; a builder layout keeps its links as written, so the import now writes the public form there: button links and the links inside text widgets, for every link that resolves to an imported page or term.
- **Compatibility.** Builder pages imported from now on, and builder pages a re-sync rebuilds, link straight to the slash address. Links to addresses the import does not know stay as written. Sites with the trailing slash off are unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan lists synced patterns copied over REST too

- **What.** WordPress fills each synced pattern (reusable block) into the page it renders, so an import from the site's address brought the pattern's content across, but as an unlinked copy in every page, and said nothing; the concept map in **Coming from WordPress** tells owners a synced pattern becomes a block that "stays linked to its source". With the application password the import now reads the pattern references in each page's raw body and lists every pattern, with its title, the way an export-file import does: "synced pattern "Opening hours" copied into 3 items: the copies are not linked, so change each one on its page". The concept map and the **What comes across** table now say that an import copies patterns.
- **Compatibility.** Scan and report warnings and docs only; what is imported is unchanged. Without an application password WordPress sends no raw body, and patterns are not listed.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: editing an imported page in the builder no longer hides its text

- **What.** A page whose text is only its body, which is every block-editor, classic-editor, Kadence Blocks, Spectra and GenerateBlocks page the WordPress import makes, opened in the builder as an empty "Start this page" canvas, although the public page showed its text. Adding a block and selecting **Update** then replaced the public page with that block alone: the imported text, images and title disappeared from the site. The builder now opens such a page on its text, as one Content section headed by the page title (no title on the home page), the way the public page showed it. The text can be typed on the canvas, and **Update** keeps it on the page next to what was added. The save moves the body into the page's layout, so it is stored once.
- **Compatibility.** Pages of the page type that have a body and no builder layout. Nothing changes until such a page is saved in the builder; the public page then shows the same text inside a Content section, in a column 2rem wider than before. Other content types keep their body as it is. A page saved on an earlier release, whose text is already hidden, is not repaired by this change.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: restoring a version from before the builder brings its text back

- **What.** Restoring a page's version from before it was first saved in the builder, such as the version the WordPress import created, kept the page's current builder layout. The confirmation said "The content becomes version 1 again", a new "Restored from version 1" version was added, and the public page did not change: it shows the builder layout in place of the body, so an owner whose imported text had disappeared after a builder save could not get it back from **Versions**. Such a version is now restored without the current layout, so its text shows again. A version that has a layout, or the older list of sections, restores as before.
- **Compatibility.** Restores of versions that have neither a builder layout nor sections, on content types that take a builder layout. The layout that was current stays in the version history and can be restored in turn.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the Pick your look button no longer names a theme you did not pick

- **What.** On the WordPress import's **Pick your look** step the main button read "Use Ikigai" (the theme that matches the old site), whichever card was selected. An owner who picked another look was told Ikigai would be installed, and then got the theme they had picked. The button now reads **Use selected theme**, as the import guide already says.
- **Compatibility.** Wording only. What the step installs is unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a re-sync leaves pages you changed in the builder alone, and says so

- **What.** A WordPress re-sync with **Keep my edits on re-import** off (the default) reported every page edited in Hatamoto as "overwritten with the WordPress version". For a page changed in the page builder that was not true: the page shows its builder layout in place of its body, so the run wrote the WordPress text under the layout and nothing visible changed. An imported Elementor page kept its edited layout the same way. The owner was told the WordPress changes were in, and they were not. Such a page is now left alone, as an edited Divi page already was, and the report's **Edits made here** card lists it under "left alone, so the changes made to them in WordPress are not here". That card now shows both lists when a run overwrote some pages and left others alone; before, it showed only the overwritten ones. The option's help text and the import guides say that a page changed in the builder is left alone either way.
- **Compatibility.** Re-syncs only. A page edited in Hatamoto that has a builder layout is no longer written at all on a re-sync (title, SEO fields and body included); pages edited without the builder are overwritten as before. With **Keep my edits on re-import** on, nothing changes.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: classic editor audio, video, playlists and embeds work after a WordPress import

- **What.** An import from a WordPress site's address keeps the players that the classic editor's media shortcodes render. An `[audio]` player was stored with nothing to play (the file sat in a `<source>` the page keeps no copy of); it now plays the imported file. A `[video]` player, which pages cannot show, became a link whose text was the old file address, and the report listed it under "wp-content addresses left in the text" by page id; it is now a link that reads "Play the video (file name)" to the imported file, and the page is listed under **Pages to review** with "video player replaced by a link to the file". A video block of the block editor is treated the same way. A `[playlist]` became an empty player; it now becomes a player for each track under its title (a video playlist, a link for each video). A classic `[embed]` or a bare YouTube or Vimeo address arrived as a player of fixed width that pushed a phone screen sideways; it now sits in the same responsive frame as a block editor embed.
- **Compatibility.** Imports over the site's address, and re-syncs, which update those pages. An export-file import still removes these shortcodes and lists them, as before. Other videos, such as a page builder's background loop, are left as they were.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: a long site name no longer pushes the built-in theme's header off a phone screen

- **What.** In the built-in theme the site name in the header stayed on one line on phones, so a name like "Spoke and Chain Cycles" pushed the theme toggle past the right edge of the screen: every page scrolled sideways, by 10 pixels on a 375 pixel phone and 65 on a 320 pixel one. The name now wraps onto a second line on screens narrower than 48rem, inside the same header height.
- **Compatibility.** The built-in theme's header on small screens. A theme that overrides `base.css` or the header is unchanged. A short name looks the same as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported pages no longer open with WordPress's teaser

- **What.** An import from a WordPress site's address stored, as each page's and post's excerpt, the teaser WordPress cuts from the body when no excerpt was written ("Our bakery since 2011 ... We still […]"). The built-in theme shows the excerpt under the title, so every imported page opened with a truncated copy of its first lines, the menu page with its price table run together into one line, and the same text with "[…]" became the meta and social description. A password-protected post got "There is no excerpt because this is a protected post." With the application password, the import now reads the excerpt as written (the edit context's raw value) and imports none when there is none. An export-file import already did this.
- **Compatibility.** Imports over REST with an application password: pages and posts without a written excerpt get no excerpt. Post cards still show the start of the body, and the meta description falls back as on any page made in Hatamoto (here the site tagline) until one is set in the SEO panel. A re-sync does not remove a teaser that an earlier import stored: clear it on the page. Without an application password the REST API has no raw excerpt, and the teaser is imported as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan lists more page-builder pages for review

- **What.** The scan and the report's **Pages to review** now list pages built with Beaver Builder when the import reads the site's address (WordPress returns their body without the builder's markers there, so they were counted as importing without changes), and pages laid out with SiteOrigin Page Builder, Kadence Blocks, Spectra or GenerateBlocks, whose columns, grids and button styles do not come across. Each reads "page builder (name): layout is not kept, review the text" and counts under **Need a look** in the expected fidelity. A page with only a heading or text block of those plugins is not listed. The scan's **Page builders** line no longer says "the text is kept, the layout is not" for every builder, which was wrong for Elementor and Divi; it now says each page is listed below with what happens to its layout.
- **Compatibility.** Scan and report wording and fidelity counts only; what is imported is unchanged. A site using these builders shows a lower expected fidelity than before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: synced patterns survive a WordPress export-file import

- **What.** A page built in the block editor holds only a reference to a synced pattern (a reusable block, `<!-- wp:block {"ref":12} /-->`), and the WordPress import from a WXR file stripped that reference with the other block comments, so the pattern's text and images were missing on every page that used it, with nothing in the report. The import now copies each published pattern's content into the pages and posts that use it, the way WordPress shows them and the way the import over the site's address already received them. Patterns inside patterns are followed; a pattern placed inside itself, or one that is not published, shows nothing, as in WordPress. Each copied pattern is listed as a warning ("synced pattern "Opening hours" copied into 3 items: the copies are not linked, so change each one on its page"), and a reference to a pattern that is not in the file is listed too.
- **Compatibility.** Imports from a file now carry the pattern content they lost before; re-syncing an earlier file import adds it to those pages. Imports over REST are unchanged. Pattern overrides (per-page text of a pattern) are not read: the pattern's own content is copied.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: custom social titles and descriptions come across from WordPress

- **What.** A WordPress import now keeps the social (Open Graph) title and description an owner set in their SEO plugin apart from the SEO title and description. They land in the page's **Social title** and **Social description** (`og_title`, `og_description`), which the SEO panel edits and the page head prints as `og:title` and `og:description`. From a WXR file both are read from the post meta of Yoast SEO, Rank Math and SEOPress. A live import reads the social title only, from Yoast's REST data or the page's own head (every SEO plugin, The SEO Framework included once it is found): plugins print an excerpt as the default social description, which cannot be told from a custom one. A social title equal to the SEO title, the page's own title, or the SEO title cut before its site name is a plugin default and is not stored. Before, both were dropped, so pages shared on social sites lost the wording the owner chose.
- **Compatibility.** Additive. A re-sync fills the fields on pages an earlier import created.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the import report counts the redirect rules it added

- **What.** The WordPress import report counted only the redirects it writes for moved addresses. A run that brought redirect rules across (from a redirects file, from the old site, or from checking broken internal links) showed **Redirects 0** and "None were needed: the old addresses are served as they are", while its Redirects section further down listed the rules it added. The **Redirects** tile and the count under **All counts** now include the added rules, and the empty **Redirects created** card says that the rules are listed further down.
- **Compatibility.** Admin report only.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the import says what it does with form mail and past entries

- **What.** On the WordPress import options page, **Also import past entries** now says that it works for Gravity Forms only, when its forms are read with the application password. An owner of a WPForms, Ninja Forms or Contact Form 7 site who switched it on learned only from the report that nothing was copied. The guides said that form mail settings are not imported; they are, in part: the first notification's recipient, subject and reply-to come across, and the pages now say so and list what does not.
- **Compatibility.** Wording only. No change to what the import does.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported form redirects stay on the new site

- **What.** A WPForms form whose confirmation was **Show Page** now sends visitors to that page on the new site; before, the setting was dropped and visitors saw the stock "Thank you for your submission!" instead of the owner's thank-you page. A form redirect that pointed at an address of the old WordPress site now keeps only its path, such as `/thank-you/`, so visitors are no longer sent back to the old site while it is still up, or to a dead address after it is gone. Redirects to other sites are left as they were. When the page a confirmation showed is not in the source, the report says "page confirmation not carried: the page is not in the source".
- **Compatibility.** Import only. Forms imported earlier keep their redirect: change it under Forms, in the form's Settings.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import reports Fluent Forms

- **What.** The scan and the import now know Fluent Forms. Its forms cannot be converted, so a page that had one is listed under **Pages to review** with "form removed: Fluent Forms", the scan names the plugin under Forms, and the form's markup is taken out of the page. Before, the import said nothing and the page kept the form's labels, options and button text as loose text with no form around them, so the owner only found out when enquiries stopped. In a WordPress export file the Fluent Forms and Formidable blocks used to vanish without a word; they are now reported the same way.
- **Compatibility.** Import only. Pages imported earlier keep the loose text: remove it by hand, or import again.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: no Ninja Forms merge tags in imported success messages

- **What.** A Ninja Forms success message such as "Thanks {field:your_name}, we will call you." used to come across with the tag as typed, so visitors to the new site read "{field:your_name}" after they sent the form. A Hatamoto success message is plain text, so the importer now removes merge tags from it, as it already did for Gravity Forms and WPForms.
- **Compatibility.** Import only. Forms imported earlier keep the tag: edit the message under Forms, in the form's Settings.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: WPForms spam traps stay out of rebuilt forms

- **What.** When a WordPress import rebuilds a WPForms form from its page (no export file was added), it no longer turns the WPForms spam trap into a visible field. WPForms 1.9 and later put a hidden text field before a random field of every form, labelled with words taken from the other labels ("call What to"), and hide it with a style rule that its script adds. The importer now reads that rule and leaves the field out, so the new form has only the fields the owner built.
- **Compatibility.** Import only. Forms imported earlier keep the extra field: delete it in the form builder, or delete the form and import again.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported Ninja Forms forms land on their page

- **What.** A WordPress import read with an application password now puts an imported Ninja Forms form back where it was on the page. In the REST edit context Ninja Forms renders the form a second time, so its wrapper reads `nf-form-2_1-cont`; that id was not recognised, and the form was dropped from the page and listed as removed even after its export file was uploaded. The export file of Ninja Forms 3 has no form id of its own, so the id is now also read from the `parent_id` every field carries, which matches the export to its shortcode on sites with several Ninja forms. Without an export file, the report now names the Ninja form and asks for the file, where before it said nothing.
- **Compatibility.** Import only. A re-run of an earlier import matches the export by its old made-up id no longer, so the form is created once more under the next free slug; delete the older copy.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: imported redirects answer with one 301 on a trailing-slash site

- **What.** With the trailing slash setting on (a WordPress import turns it on when the permalinks end in `/`), the redirects a WordPress import writes pointed at the page's address without the slash. Each old address then answered with two 301s, `/old` to `/page` to `/page/`, and search engines follow a chain more slowly than one hop. The import now writes the target in the site's public form when it is a page or term it imported: rules from a redirects file or from the old site, the redirects found by checking broken internal links, and the redirects for addresses that moved. A target the rule names that the import did not map is kept as written.
- **Compatibility.** A re-sync updates the redirects an earlier import wrote; a rule the owner edited is left alone, as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: The SEO Framework's page values come across

- **What.** A WXR import of a site that runs The SEO Framework now brings each page's and post's SEO title, meta description, canonical address, noindex and social image across. The importer already named the plugin in the scan report but read none of its post meta, so every page fell back to its plain title and an excerpt, and a page marked noindex became indexable and was listed in the sitemap. A TSF title gets the site name added, as TSF does, unless the editor ticked "Remove the site title"; then it is printed as written.
- **Live import.** The SEO Framework registers no REST routes, so a live (REST) import never noticed it and read no per-page values either. When no REST route names an SEO plugin, the scan now reads the plugin's comment in the old home page's `<head>` and, for TSF, reads each published page's head as it already did for plugins it found by route.
- **Compatibility.** Additive. When an item also carries Yoast, Rank Math, SEOPress or All in One SEO values, those still win. A live scan of a site whose REST API names no SEO plugin makes one more request (the home page).
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress import keeps the canonical address

- **What.** A canonical address set in Yoast, Rank Math or SEOPress that names another page now reaches the imported page: it is written to `canonical_url`, so the SEO panel shows it under **Advanced > Canonical address** and the page head prints it. Before, it was stored under `seo.canonical`, which nothing reads, so every imported page printed its own address. A canonical on the old site keeps only its path (`/services/lawn-mowing/`), so it names the new site once the domain moves; one on another site is kept whole. A canonical without any other SEO value on the page is now imported too.
- **Compatibility.** Pages imported before keep their `seo.canonical` value and still print their own address; run **Re-sync from the old site** before cutover, or set the canonical in the SEO panel. A canonical the head could not print (a relative path, or an address that is not http or https) is left out.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Redirection plugin rules come across without an export file

- **What.** A WordPress import over the REST API with an administrator's application password now reads the Redirection plugin's rules and groups (`redirection/v1`) and imports them as redirects, as it does with an uploaded export. The scan shows a **Redirects** row (`Redirection: 2 rules read with the app password; they are imported as redirects`) instead of listing `redirection/v1` under other plugins, and the report counts them as "Redirection plugin on the old site". Without the password, or when the read fails, the scan asks for the plugin's export file. Before, the rules were lost unless the owner found and uploaded the export, which the import guide did not mention.
- **Fixed.** A rule switched off in Redirection 5.x came back as a live redirect: its exports and its REST API mark it `"enabled": false`, and the importer only read the older `"status": "disabled"`. Both are read now, for rules and for groups.
- **Compatibility.** A redirects file given to the run (wizard or `--redirects-file`) replaces the rules read from the site, so nothing changes for an import that uploads one. A scan with credentials makes two more requests (more for over 200 rules) when the site runs Redirection.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the WordPress scan says why it cannot read a site

- **What.** Two scan failures now explain themselves, in the import wizard and in `hatamoto import wordpress`. A wrong or refused application password used to fail later with a raw WordPress error from the pages listing (`HTTP 400 rest_invalid_param ... Status is forbidden`); the scan now asks WordPress who the password belongs to first (`/wp/v2/users/me`) and, on a 401 or 403, says that WordPress did not accept the username and application password, what to check, and that a site without HTTPS, a security plugin or a host can switch application passwords off. A site on a private or reserved address used to fail with "is the URL right and the REST API enabled?"; the error now says the import does not read from such addresses and names `--allow-private-hosts` for a copy on the owner's own network.
- **Compatibility.** A scan with credentials makes one more request. Only a 401 or 403 from that request stops the scan; a site without the users route scans as before.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Contact Form 7 forms keep their fields in a REST import

- **What.** A WordPress import over the REST API (site address and application password) read each Contact Form 7 form's template from `properties.form` as a string. Contact Form 7 serves that property as an object, with the template in `content` and the parsed tags in `fields`, so every form came across with no fields: the contact page showed a form with only a Send button. The importer now reads `content` (a plain string still works). Imports from a WXR export file were not affected.
- **Compatibility.** Forms imported before keep their empty field list; run the import again (a re-sync updates them) or add the fields in the form designer.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the captcha shows on theme forms without the hm-form class

- **What.** The default theme's `hm.js` drew the captcha widget only inside `form.hm-form`. A theme that writes its own form markup and keeps the `data-hm-captcha` element, as the theme guide says to, got no widget, so once the spam check was on the server refused every send. `hm.js` now draws the widget in any form that holds that element and sends the form as a normal post once there is a token. Such a form is not turned into a JSON post, and its success redirect is unchanged. A native post that is sent before the check has a token is no longer sent: the form shows "The spam check could not be completed. Please try again." and keeps what was typed. This also applies to forms that carry the `hm-form` class but no `data-hm-form` (the form widget).
- **Compatibility.** Additive for forms with no captcha. A form that has the captcha and the `hm-form` class used to post as soon as the widget had loaded, even without a token, and the server refused it; it now waits for the token.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: type change impact

- **What.** Every content type has a fingerprint, `slug@xxxx`, over its top-level fields' names, types, formats, required flags, choices, the entity type a reference points at and the editor kind (HTML, image) (titles, defaults, order and settings do not count). A type's page in the admin lists the installed plugins and theme or plugin templates that use it, with `file:line` for template lines. Saving a change that removes, renames or retypes a field, or makes one required, now shows what it can break and needs a ticked box; adding an optional field does not. `hatamoto schema impact <slug>` and `POST /api/v1/schemas/{id}/impact` give the same report without saving. A plugin can name the types it was built against with the new optional manifest field `uses_types` (SDK 0.35).
- **Compatibility.** `PUT` and `PATCH /api/v1/schemas/{id}` now answer `409` with the report (`{"error":"breaking schema change","impact":{...}}`) for a breaking change, and write nothing, unless the request has `?confirm_breaking=<token>`, where the token is the `confirm` value of the report for the same change (it depends on the stored and the proposed schema, so it stops working when either is edited). An automation that renames or removes fields over REST must send it. Non-breaking updates, kits, imports and package installs are unchanged, and no existing plugin manifest becomes invalid.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: links with tracking params use the page cache

- **What.** A request whose only query parameters are tracking parameters (`utm_*`, `gclid`, `fbclid`, `mc_cid`, `mc_eid`, `msclkid`, `dclid`, `_ga`, `_gl`, in any case) is now cached and validated like the same address without them, so a newsletter or ad link gets a cache hit and a `304`. `?utm_source=x&page=2` shares the entry of `?page=2`; a request with any other parameter (`?q=foo&utm_source=x`) is still not cached. Redirects keep the full query.
- **Compatibility.** `queryParam` and form prefill read `""` for tracking parameters, so the stored page never contains them. A theme that echoed `queryParam . "utm_source"` on the server, or a form prefilled from a tracking name, no longer shows it. Analytics is unchanged: attribution is read in the browser. On an age-gated site, tracking parameters are dropped from the address the visitor returns to after confirming their age.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: plugin events

- **What.** A plugin can declare events and publish them, and other plugins can receive them (SDK 0.35). Events wait in a Postgres queue and are delivered at least once, with retries after 1, 5, 15 and 30 minutes and then a dead-letter state. A plugin's page gets an **Events** tab with the links to other plugins (one switch each), delivery counts and a **Retry failed** button. **Settings > Webhooks** can forward a declared event as `plugin.<plugin>.<event>`; fields a plugin marks as personal are sent only to a subscription with **Include personal data** ticked. The new warning permission `events.personal` lets a receiver see those fields, and an update that newly asks for it needs confirmation.
- **Compatibility.** Additive. SDK 0.35.0 also serves plugins built for `^0.5` to `^0.34`. A manifest that uses `emits`, `subscribes` or `events.personal` must declare `^0.35`. The envelope and fields of core webhook events are unchanged.
- **Migration.** Adds `hatamoto_plugin_events`, `hatamoto_plugin_event_deliveries` and `hatamoto_plugin_event_links_off`, and the column `hatamoto_webhooks.include_personal` (default false). **Rollback floor:** unchanged. An older binary ignores the new tables and the column.

## Next release: `hatamoto gallery` builds static theme demos

- **What.** `hatamoto gallery build <theme>@<version> --package F --bundle PATH --out DIR` renders a theme over a sample-content bundle in a throwaway database and writes `demos/<theme>/<version>/` as plain files, with every address rewritten to `/t/<theme>/`. It probes one page of every kind the theme has a layout for (home, post, archive, page, 404 and more) and fails the build with the reason when one does not render. `publish` points a per-theme `current` link at a built version, `list` shows the build ledger, and `gc` removes old and failed versions. `deploy/gallery/gallery.caddy` serves the folders with no application and no database. See [THEME_GALLERY.md](THEME_GALLERY.md).
- **Compatibility.** Additive. No change to the theme package format, `theme.json`, the plugin API or registry rules. A build needs `HATAMOTO_GALLERY_PG_URL`, a Postgres server whose role can create databases; it never uses the site database for rendering.
- **Migration.** Adds `hatamoto_gallery_builds`, the build ledger, which no earlier release reads. **Rollback floor:** unchanged. An older binary ignores the table.

## Next release: the Overview becomes an Inbox

- **What.** The Overview (`<admin>/`) is now one column: an **Inbox** of what needs you, with a garden picture of one plant per item, and for owners a **Health** tab (`?view=health`). Items are the health checks that are not OK, drafts untouched for 14 days, new form submissions, comments waiting for review, missing pages with 100 hits or more, the launch checklist and the page protection prompt. Each person can tick an item off (it flowers for the rest of the day, then is hidden), and every row has a menu with Dismiss 90 days and Turn off for me. A tick lapses when the facts behind it change or the item goes away; a dismissed item stays hidden for 90 days and a turned-off item stays hidden until it is turned on, whatever changes. The profile page lists both with Restore and Turn on buttons, and the Inbox footer links to them. The old KPI, Activity, Comments, Missing pages and launch checklist cards are gone; stats and activity are in Analytics. The page protection item has a **Turn on protection** button, which replaces the card's buttons, and the routes behind "Not now" and "Hide checklist" stay but no longer have a button. New routes: `POST <admin>/overview/mark` and `POST <admin>/profile/overview/restore`.
- **Compatibility.** Admin UI only; the public site, API and plugin surfaces are unchanged. Marks are per user and are not audited.
- **Migration.** Adds `hatamoto_overview_marks` (one row per user and item, removed with the user), with `until` and `title` columns and a state check that also allows `dismissed` and `off` (a contract marker, unused since v1.5: no release before this one reads the table). **Rollback floor:** unchanged. An older binary shows dismissed and turned-off items again, and it may delete such marks once their item is gone.

## Next release: email presets for common sending services

- **What.** **Settings > Email** (and the first-run email step) lists twelve more providers next to Custom, Amazon SES and Gmail: Brevo, Elastic Email, Mailgun (US and EU), MailerSend, Mailjet, Postmark, SendGrid, SendLayer, SMTP.com, SMTP2GO and SparkPost (US and EU). Each fills in its SMTP host and starts at port 587 with STARTTLS, like the Gmail preset. These services already worked through **Custom**; the presets save looking up the host. The Email guide lists what each one expects as the user name and password.
- **Compatibility.** Additive. Saved settings are unchanged. Fixed-host presets now come from one table (`mailsettings.FixedPresets`); Gmail keeps its value `gmail` and host.
- **Migration.** None (the provider is a text column validated in Go). **Rollback floor:** unchanged. An older binary keeps sending through the saved host; its form shows the provider as **Custom** with that host filled in.

## Next release: the theme stylesheet bundle is minified

- **What.** `/theme/assets/theme.<hash>.css` is served without comments and without the whitespace that carries no meaning, which takes about a fifth off the default theme's bundle (the "Minify CSS" audit). Rules, strings and `url()` targets are unchanged. Additional CSS (`custom.<hash>.css`) is served as the owner wrote it.
- **Compatibility.** The bundle file name changes once (its bytes changed). A theme that depends on a comment surviving in the bundle, for example to read it from the served file, no longer finds it.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: themes can preload their fonts

- **What.** `theme.json` takes `"preload": ["fonts/body.woff2"]`, a list of up to 4 font or image files under `assets/`. Public pages carry a `<link rel="preload">` for each in `<head>`, with the same versioned address the stylesheet bundle uses, so the font is requested next to the stylesheet instead of after it (the "network dependency tree" and LCP audits). Nothing changes for a theme that does not set it; the default theme sets nothing.
- **Compatibility.** Additive. An older Hatamoto ignores the key. The versioned addresses need the release that versions theme assets ("theme fonts, scripts and images are cached for a year").
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: theme fonts, scripts and images are cached for a year

- **What.** The fonts and images a theme's stylesheet bundle refers to with `url()`, and the theme's `hm.js`, are now linked with `?v=<content hash>`. A request that carries a file's current version gets `Cache-Control: public, max-age=31536000, immutable`; any other request keeps the five-minute cache. Theme templates get `asset "path"` to version their own links. This clears the "Use efficient cache lifetimes" audit for theme assets and makes repeat visits skip those requests.
- **Compatibility.** Additive. The bundle file name changes once per theme (its text changed), and `/theme/assets/hm.js` is now linked with a query; the old plain URLs still work with the five-minute cache. A theme that uses `asset` fails to parse on an older binary (`function "asset" not defined`). `/media/` is unchanged: a replaced file keeps its address, so it stays `max-age=86400, must-revalidate`.
- **Migration.** None. **Rollback floor:** unchanged, but a theme that uses `asset` must be switched back first.

## Next release: forms can delete submissions after 6 months

- **What.** A form's Settings tab offers "6 months" (180 days) under "Delete submissions after", between 90 days and 1 year. The daily retention purge deletes those forms' submissions, spam included, and their files after 180 days. The REST API and kits accept `retention_days: 180`; any other value except 30, 90, 365 and 0 is still refused.
- **Compatibility.** Additive. Existing forms are unchanged and the default stays Never.
- **Migration.** None. **Rollback floor:** unchanged. No data is at risk: an older release does not purge a 180-day form, so its submissions are kept. But it refuses every designer save of that form (fields, status and settings) and the duplicate action until the period is 30 days, 90 days, 1 year or never. Before rolling back, switch such forms to 1 year or another listed value.

## Next release: plugins can answer paths under their page prefix

- **What.** A plugin that declares `page_path_fallback` (SDK 0.34) next to `page_path_prefixes` gets `render.page` for a path under its prefix that has no page, such as `/item/x` when a page exists at `/item`. The base page's template renders, and the plugin claims the path with `path_found` and may set the page `title`. Without a claim the path is still a 404. The canonical URL and `og:url` name the requested path, and themes get `.PathFallback`.
- **Compatibility.** Additive. Plugins without the field behave as before. An older core ignores the field, so such pages are 404 there. A manifest that uses it and admits SDK 0.33 is refused at load. Only one plugin may own a prefix.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the theme form script keeps typed input when the fallback post fails

- **What.** When the default theme's `hm.js` cannot post a form as JSON (a server error or no network) it falls back to the native form post. It now saves what the visitor typed in `sessionStorage` first, marked as a fallback draft, and refills the form only when they land back on the page with `?form_error=1`. On any other page (`?submitted=1`, or a later page that carries the same form) the saved values are dropped, not restored. The draft kept for the stale-cache reload is unchanged. File inputs are not kept.
- **Compatibility.** Additive. The values stay in the visitor's browser tab only, and are removed as soon as the form reads them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the theme form script follows the success redirect

- **What.** When a form has a success redirect URL (`settings.success_redirect_url`), the default theme's `hm.js` now goes there after a successful submit, as the form widget already did. It still dispatches `hm:conversion` first, once per submit. Only `http` and `https` targets are followed; any other value, or one that does not parse, keeps the inline thank-you message. Before, `hm.js` always showed the inline message, so sites that count leads by thank-you page views lost them.
- **Compatibility.** A form with a success redirect URL now navigates away where it used to show a message; a site that set one and relied on the inline message should clear the setting. A form without one is unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: the theme form script ignores a double submit

- **What.** The default theme's `hm.js` sends a form once. A double click or double tap on Send used to post twice, so the site owner got the enquiry twice and tag scripts saw two `hm:conversion` events. A second submit while the first is in flight is now ignored; a refused message (422) or a failed spam check lets the visitor send again.
- **Compatibility.** Additive. A theme that ships its own copy of `hm.js` keeps its behaviour.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: entries can reference other entries in themes

- **What.** Theme templates get `refs value` and `ref value`, which turn a stored reference (an entry id or a slug, one value or a list) into published entry cards, and `query` takes `ref` and `ref_to` to list the entries whose reference attribute holds a given entry id. Cards carry the entry `ID`, which is empty on scheduled items and on items from a plugin data source.
- **Compatibility.** Additive. A `query` dict that already passed a `ref` or `ref_to` key, which was ignored before, now gives an empty result unless both are set. A theme that uses `refs` or `ref` fails to parse on an older binary (`function "refs" not defined`).
- **Migration.** None. **Rollback floor:** unchanged, but a theme that uses the new functions must be switched back first.

## Next release: kinds of organisation and more business types

- **What.** Settings > SEO > General has a **Kind of organisation** select (Organisation, Corporation, NGO, Music group, ...); the site graph's `#organization` node prints it as its `@type`. The business type list adds food types (Winery, Brewery, Distillery, Ice cream shop, Fast food restaurant, which print reservations and the menu), MedicalClinic, Physiotherapy, and place and worship types (Museum, Place of worship, Church, ...), which print without `priceRange`, `currenciesAccepted` and `paymentAccepted`. The select shows readable labels. The SEO API and MCP tools take the new `org_type` section; an unknown value is refused.
- **Compatibility.** Additive. A site that changes nothing prints `Organization` as before. A `render.site_graph` filter should find the organisation node by its `@id` (`#organization`), not its `@type`. After a rollback the older binary keeps working, but its next SEO save drops the kind of organisation, which must be set again after upgrading back. A business card saved with a new type still renders, but must pick another type before it can be saved.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: kits can carry forms

- **What.** A kit can carry forms (`forms` in `kit.json`). The review screen lists each form to be created with its own switch, on by default; a form the site already has is kept as is. Forms are created before pages, so a page that names one shows it on first view. Notifications go to the site's admin email.
- **Compatibility.** Additive. An older Hatamoto refuses a kit with forms at the unknown key `forms`; such a kit declares `^0.32` and lists `kit.forms` in `requires`.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: comment pages stay shared-cacheable

- **What.** An entry with an open comment form is sent `Cache-Control: public, max-age=60, s-maxage=300` again, with a validator, instead of `private, no-cache, no-store`. The page holds no form and no token: the form and its single-use token load from the same origin (`GET /-/comments/form/{entityID}`) when the reader scrolls near it. Without JavaScript, a "Leave a comment" link reloads the page with the form in it. Gated entries keep `private, no-cache`.
- **Compatibility.** A theme's htmx form is initialised again after it loads. A CDN in front of the site now caches these pages. Spam protection is unchanged: tokens are still bound to the visitor's network, work once and expire after 4 hours. Views that are personal (a signed-in commenter's own comments, a notice or error after posting, a preview, a query string) still show the form inline and stay private.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: plugin mail can carry List-Unsubscribe

- **What.** `mail.send` takes an optional `headers` object with `List-Unsubscribe` and `List-Unsubscribe-Post` (SDK 0.32), so a plugin that sends bulk mail can offer one-click unsubscribe. Every other header name is refused, and so is a value that is not a bracketed `https` or `mailto` URI.
- **Compatibility.** Additive. A plugin that does not set `headers` sends the same messages as before. A plugin that sends it declares `^0.32`.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: webhook secrets stay out of the logs

- **What.** The access log, the panic log and the plugin route-failure warning show `/p/<plugin>/hooks/<provider>/[redacted]` instead of the path segments after the provider, which can hold a webhook secret.
- **Compatibility.** A log reader that matched the full path of a plugin webhook sees the redacted form.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: content types can point at the site's organisation

- **What.** A content type's JSON Schema can list schema.org properties in `x-schema-org-site-org` (for example `hiringOrganization`). Each one prints in the entry's JSON-LD as a reference to the site's organisation node, unless the entry supplies a value for that property. Saving refuses a name outside the allowed list, more than 8 names, a duplicate or a value that is not an array. The key needs the root `x-schema-org-type`.
- **Compatibility.** Additive. An older binary ignores the key and prints no reference.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: every row of the analytics lists

- **What.** Analytics > Traffic no longer stops at ten sources, campaigns, landing pages and countries: each list shows ten rows at a time with a pager under it, and its own page number in the address (`spage`, `cpage`, `lpage`, `gpage`), so paging one list keeps the others, the date range and the touch. The **Most fetched pages** lists on Content (`tpage`) and on an agent's page (`ppage`) page the same way. A later page keeps the bar scale of the first, and pager links return to their card.
- **Compatibility.** Additive. A page number past the end shows the last page.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: gated entries are never shared-cached

- **What.** The anonymous teaser of a gated entry is sent `Cache-Control: private, no-cache` with `Vary: Cookie` and is not stored in the page cache. A reader who just joined no longer sees the teaser for up to 60 seconds in the browser or 300 seconds in a CDN. Public pages are unchanged.
- **Compatibility.** A CDN in front of the site no longer caches gated pages: every view of one reaches the server and is rendered there.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: Tag Manager containers work under the page policy

- **What.** Everything about a Tag Manager container is set on the Google Tag Manager form. **Your container runs** has a box per tag: a ticked tag shows **Runs in Tag Manager**, needs no ID and adds its hosts to the page policy without Hatamoto loading a second copy; the per-tag Through Tag Manager switch is gone. **Allow Custom HTML tags** adds `'unsafe-inline'` to `script-src`, so Custom HTML tags run, also with a theme that uses strict scripts (the default theme does). **Allow Custom JavaScript variables** adds `'unsafe-eval'`, without which those variables are empty. **Extra hosts** (one per line, `*.example.com` for every subdomain, at most 20) are allowed for scripts and connections, for tags with no box and Google's country domains such as `www.google.com.au`. A first Tag Manager set-up starts with Google Analytics 4, Google Ads and Custom HTML tags ticked.
- **Tag Manager.** The Tag Manager row also allows connections to `https://www.google.com` and the hosts of Preview mode (`tagmanager.google.com`, `fonts.googleapis.com`, `fonts.gstatic.com`), as Google's [CSP guide](https://developers.google.com/tag-platform/security/guides/csp) lists. Tags the container runs, the switches and the extra hosts apply only while Tag Manager is on with a container ID.
- **Compatibility.** A site with Tag Manager on gains the Preview mode and `www.google.com` hosts in its page policy. A tag set to run through Tag Manager while Tag Manager is off no longer adds its hosts. An older binary ignores the switches and the extra hosts, so they stop applying after a rollback, and its next save of the Tracking page drops them.
- **Migration.** None. **Rollback floor:** unchanged.

## Next release: tags can run Through Tag Manager

- **What.** In Settings > Privacy & tracking > Tracking, every tag except Google Tag Manager has a **Through Tag Manager** switch, also for tags from a tag pack. A tag with it on adds its hosts to the page policy and loads nothing of its own: no script, no boot entry and no `noscript`. Its ID is optional.
- **Tag Manager.** The Google Tag Manager row allows only `https://www.googletagmanager.com`. The tags a container runs get their hosts from their own row, turned on Through Tag Manager.
- **Compatibility.** An older binary ignores the new setting: a tag set Through Tag Manager with a stored ID loads its own script again, beside the container, and one without an ID is not loaded and adds no hosts, so the container's Google Analytics 4 and Google Ads tags are blocked by the page policy again. It also blocks every save of the Tracking page until you turn it off, and a save on the older binary drops the switch, so check those rows after updating again.
- **Migration.** `202612101200_tracking_via_gtm` updates the tracking settings data: where Google Tag Manager is on with an ID, the Google Analytics 4 and Google Ads rows that are off are turned on Through Tag Manager. Rows already on, and stored IDs, are kept. A site with Tag Manager on therefore gains the Google Analytics 4 and Google Ads hosts in its page policy on upgrade; if your container runs neither tag, turn those rows off. **Rollback floor:** unchanged.

## Next release: Google tags follow Google's CSP guide

- **What.** In Settings > Privacy & tracking > Tracking, the Google Analytics 4 row also allows `https://*.google.com` for connections, so hits Google sends to `analytics.google.com` itself are no longer refused by the page policy. The Google Ads row also allows scripts from `https://www.google.com` and connections to `https://www.googletagmanager.com` and `https://pagead2.googlesyndication.com`. These are the hosts Google lists for these tags in its [CSP guide](https://developers.google.com/tag-platform/security/guides/csp).
- **Call conversions.** The Google Ads row also allows scripts from `https://www.gstatic.com`. Google Ads website call conversions (the tag that swaps your phone number for a Google forwarding number) load `/wcm/loader.js` and a `/call-tracking/` script from it; the CSP guide does not list this host.
- **Compatibility.** The page policy only widens while those rows are on. Nothing changes for a site with them off, but an upgrade turns them on for a site with Tag Manager on (see the Through Tag Manager note above).
- **Migration.** None. **Rollback floor:** unchanged.

## v1.5.1: long-form blocks and Settings > Embeds

- **What.** The blog editor gains Footnote, Pull quote, Gallery, Audio and File blocks, and the library accepts MP3, M4A, OGG and WAV audio. Owners manage the video and media providers editors may embed in **Settings > Embeds**. See [Blog editor](ADMIN.md#blog-editor-v1-13) and [Long-form block classes](THEMES.md#long-form-block-classes).
- **Compatibility.** `HATAMOTO_EMBED_HOSTS` now adds hosts instead of replacing the defaults. The stock allowlist grows from YouTube and Vimeo to the eight default providers; to restrict it, switch providers off in Settings > Embeds.
- **Migration.** None (one `theme_extra` key). **Rollback floor:** unchanged. An older binary ignores the key and goes back to YouTube and Vimeo, with the environment list as a replacement.

## v1.4.7: plugins can seal their own values (SDK 0.30)

- **What.** The permission `data.seal` and the host functions `data.seal` and `data.open` let a plugin keep a value of its own, such as an API token, encrypted at rest with AES-256-GCM under a key derived from the server secret and bound to the plugin and a context string. See [Sealed values of a plugin](PLUGIN_API.md#sealed-values-of-a-plugin-sdk-030).
- **Compatibility.** Additive. The SDK is 0.30.0; a plugin that relies on the functions declares `"sdk": "^0.30"`. Existing plugins are unaffected. When the server secret changes, values sealed before can no longer be opened, as with write-only settings.
- **Migration.** None. **Rollback floor:** unchanged for the schema. An older binary does not know the `data.seal` permission, so rolling back below this release after a plugin was granted `data.seal` needs that plugin removed first.

## v1.4.7: backups are encrypted before they leave the server

- **What.** Settings > Backups & recovery > Backups has a **Backup encryption** card (owners only). Set one key: a key pair generated in the browser (the private key is shown once and never sent to the server), a pasted [age](https://age-encryption.org) public key, or a passphrase, stored sealed with the server secret. With a key set, admin downloads arrive as `<id>.tar.age` and off-site copies are uploaded as `<prefix><id>.tar.age`. Local archives, pre-update backups included, stay plain `.tar`, so a rollback or a restore on the server needs no key. `hatamoto backup restore` takes `--identity <file>` or `--passphrase-stdin` (or asks for the passphrase on a terminal), also with `--from-offsite`. See [Backup encryption](BACKUPS.md#backup-encryption).
- **Fails closed.** If a configured key cannot be read, for example a passphrase after a restore under another server secret, off-site uploads fail and downloads are refused until the key is set again. Nothing falls back to plaintext. Turning encryption on, changing the key and turning it off ask for the password again.
- **Compatibility.** Off by default; nothing changes until an owner sets a key. Existing archives and off-site copies are never re-encrypted, renamed or deleted, and plain `.tar` archives list, download and restore as before. Encrypted downloads are streamed, so they have no size and cannot be resumed. Keep every old private key or passphrase for as long as you keep copies made with it.
- **Migration.** Adds the table `hatamoto_backup_encryption` (additive). **Rollback floor:** unchanged for the schema. An older binary ignores the table, so off-site uploads are unencrypted again after a rollback, and it neither prunes nor restores (`--from-offsite`) `.tar.age` copies.

## v1.4.7: install stats report feature flags and a public IP address, with no banner

- **What.** The daily install stats report adds eight keys: `comments_on`, `static_mode`, `sso_on`, `locales_bucket` (`1`, `2-3` or `4+`), `forms_in_use`, `offsite_backups_on`, `csp_enforced` and `wp_imported`. Each is yes/no except the locales range; a key Hatamoto cannot read is left out. They say nothing about content or visitors. When the site address is a public IP address instead of a domain, `host` now carries that address; private, loopback, link-local, shared (CGNAT), reserved and documentation addresses are still left out. See [Install stats](site/operate/install-stats.md).
- **Banner removed.** The one-time "Hatamoto shares usage stats" owner banner and its **Got it** action are gone. Settings > Updates is where stats are described and turned off. Its help now reads "Version, site address, theme, plugins, which features are on (yes/no) and error counts, once a day." `HATAMOTO_TELEMETRY=off` still rules stats out.
- **Compatibility.** Stats stay on by default, and an owner who turned them off keeps that choice. No SDK or ABI change.
- **Migration.** None. **Rollback floor:** unchanged. An older binary sends the smaller report and drops IP addresses from `host`. An install that was switched on by default and never acknowledged the banner sees it once more after a rollback.

## v1.4.7: a read-only public content API, off by default

- **What.** Three `GET` routes under `/api/v1/public` give other programs the published content as JSON: `content/{schema}` (a page of entries), `content/{schema}/{slug}` (one entry) and `terms/{kind}` (terms with their entry counts). An entry has `id`, `schema`, `slug`, `url`, `title`, `excerpt`, `published_at`, `updated_at`, `author` and `terms`. Lists page with `page` and `per_page` (1 to 100) and answer `meta` with the totals. Answers are cached for 60 seconds, carry a weak `ETag` and honour `If-None-Match`. The owner turns the API on in **Settings > Integrations > Public content API**. See [Public content API](site/admin/public-content-api.md).
- **Compatibility.** Additive. The API is off by default, so nothing changes until the owner turns it on. While it is off every route answers `404`. Entries that opt out of `llms.txt` or are noindex are never listed.
- **Migration.** One expand-only column, `hatamoto_site_config.public_content_api`. **Rollback floor:** unchanged. An older binary ignores the column and has no routes, so they answer `404`.

## v1.4.7: the plugin and theme directory sections leave core

- **What.** Core no longer ships the `plugin_directory` and `theme_directory` sections, the registry detail pages at `/plugins/<name>` and `/themes/<name>`, or the default theme's `registry` layout and its styles. The two sections are gone from the add-section picker. A page that still uses one renders nothing visible in its place (an HTML comment, `<!-- unknown section type: plugin_directory -->`); the rest of the page is unchanged. `hatamoto registry page` and **Browse plugins** / **Browse themes** in the admin are unchanged, and so are `HATAMOTO_REGISTRY_URL`, `HATAMOTO_DEVELOPER_REGISTRY_URL` and `HATAMOTO_REGISTRY_ALLOW_HTTP`.
- **Theme authors.** The `PageView` fields `Registry`, `PluginDirectory` and `ThemeDirectory`, the `PluginCard`, `ThemeCard` and `PermLine` types and the optional `registry` layout are removed; a theme's `layouts/registry.html` is no longer read (the server logs a warning). The default theme's strings for these templates (`registry_*`, `plugin_dir_*`, `theme_dir_*`, `permission_one`, `permission_other`, `developer_note`, `by`, `more`, `source`, `warning`) are removed. A theme layer's `{{t}}` lookup falls back to the strings of the layers below it, down to the default theme, so a third-party theme that never declared `by`, `more`, `source` or `warning` itself and used them now gets the raw key as text; declare the keys in its own `theme.json` strings. A page whose HTML carries `data-hm-directory` still gets the 60-second shared-cache lifetime.
- **Theme templates that read removed fields now fail.** A template that reads `.Registry`, `.Page.PluginDirectory` or `.Page.ThemeDirectory` fails at execution. A layout or partial that does fails the install smoke render, so the theme is refused. A theme's own `sections/plugin_directory.html` or `theme_directory.html` still installs and still registers the type, but errors on every page that uses it; delete those templates and any such guards.
- **Admin.** Without force, activating a theme or updating the active one may list `plugin_directory` or `theme_directory` among the missing section types when a page still has such a block. Remove those blocks from the page, or force the change.
- **Compatibility.** No SDK or ABI change. These parts of the theme contract are removed without the usual notice period, as a recorded exception (see [STABILITY.md](../STABILITY.md)).
- **Migration.** None: page content is not changed. **Rollback floor:** unchanged; an older binary shows the sections again.

## v1.4.7: new installs enforce the Content Security Policy

- **What.** A new install (installer, Docker compose or plain binary) sends an enforcing `Content-Security-Policy` on public pages. Before, the default was report-only. A site that already exists is pinned to report-only by the migration, and its owner gets the Overview card "Turn on stricter page protection" ("Not now" hides it for 30 days). `CSP_ENFORCE` in the environment overrides the stored choice either way (`true` or `false`); empty or unset leaves the choice to the site. `docker-compose.yml` passes `CSP_ENFORCE` through empty, so pulling a new compose file does not change an existing site. See [Hardening](site/operate/hardening.md).
- **Plugin authors.** On new installs inline scripts, inline event-handler attributes and scripts from hosts a plugin does not declare are blocked, not only reported. Test with `CSP_ENFORCE=true`. Upgraded sites still report only until their owner turns protection on.
- **Compatibility.** No SDK or ABI change. A static export writes no headers; copy the updated server config from the hosting setup card again after switching.
- **Migration.** Adds a nullable `csp_enforce` column to `hatamoto_site_config` and sets existing rows to `false`; safe to run twice. **Rollback floor:** unchanged for the schema. An older binary ignores the stored choice and reads only `CSP_ENFORCE`, defaulting to report-only, so an owner who turned protection on drops back to report-only. Set `CSP_ENFORCE=true` before rolling back to keep enforcing.

## v1.4.6: Security None reaches a mail catcher on a private network

- **What.** **Settings > Email** accepts Security **None** for a host on a private network (Docker, LAN, Tailscale: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `fc00::/7`, link-local) when Username and Password are blank. A new `SMTP_SECURITY` variable (`starttls`, `tls` or `none`) sets the same for the environment; with `none`, `SMTP_HOST=localhost` counts as set up. At connect time Hatamoto refuses a public address, including a host name that resolves to one, and the error names the address. `docker-compose.yml` has an optional `mailpit` catcher: `docker compose --profile mail up`. See [Test with a mail catcher](site/operate/email.md#test-with-a-mail-catcher).
- **Compatibility.** None with a username or password still works only for `localhost`, `127.0.0.1` and `::1`. STARTTLS and TLS (SSL) are unchanged. With `SMTP_SECURITY` unset the environment uses STARTTLS as before. `SMTP_SECURITY` was ignored before; any value other than `starttls`, `tls` or `none` now stops startup.
- **Migration.** None. **Rollback floor:** unchanged. An older binary reads a saved None row and sends without the private-network check. An older binary ignores `SMTP_SECURITY=none` in the environment: it uses STARTTLS (so sending to `mailpit` fails) or, for `SMTP_HOST=localhost`, treats email as off. Save the settings in **Settings > Email** before rolling back.

## v1.4.6: entity upserts can ask to publish (SDK 0.28.1)

- **Plugin authors.** `changeset.entity.upsert` takes an optional `status`: `draft` (the default) or `published`; anything else is `invalid_argument`. A create that the create rule of an approved standing approval allows is published with that status. Anywhere else, and without an approval, a `published` create waits for review as before. `status` applies only when the upsert creates an entry; for an entry the source key already maps to it is ignored, so an import that always sends it keeps its updates under the standing update rules and never changes a status the owner set.
- **Compatibility.** Additive. A 0.28.0 host refuses the unknown member, so a plugin that sends `status` declares `sdk` `^0.28.1`.
- **Migration.** None. **Rollback floor:** unchanged, but a plugin that declares `^0.28.1` is refused as incompatible by an older binary, so rolling back stops it from loading.

## v1.4.6: dry run for entity updates

- **What.** `PUT` and `PATCH /api/v1/entities/{id}` take `?dry_run=1`, merge patches included, and MCP `entities_update` takes `dry_run: true`. The update runs its checks, sanitising and `before_save` filters but stores nothing and emits no events. The answer lists the `changes` (`path`, `before`, `after`) and the `version` they were built from; send that version back as `If-Match` or `version` to apply exactly that diff. See [Edit safely when several programs write](site/admin/users-and-api-keys.md#edit-safely-when-several-programs-write).
- **Compatibility.** Additive: without `dry_run` nothing changes.
- **Migration.** None. **Rollback floor:** unchanged.

## v1.4.6: merge patches for entity attributes

- **What.** `PATCH /api/v1/entities/{id}` with `Content-Type: application/merge-patch+json` merges the sent `attributes` into the stored ones (JSON merge patch, RFC 7396): only the keys sent change, `null` removes a key, nested objects merge, arrays replace whole. MCP `entities_update` takes `merge: true` for the same. The merged result is validated and stored as one version, like a full write. `If-Match` and `version` work as before; send them with a merge. See [Edit safely when several programs write](site/admin/users-and-api-keys.md#edit-safely-when-several-programs-write).
- **Default.** Unchanged: `PATCH` with `application/json`, `PUT` and `entities_update` without `merge` still replace `attributes` as a whole.
- **Migration.** None. **Rollback floor:** none for data. Before rolling back, stop clients from sending merge patches (`Content-Type: application/merge-patch+json`, MCP `merge: true`): an older binary treats them as a full replace of `attributes`.

## v1.4.6: enum and date + time annotations for JSON-LD

- **What.** A content type's JSON Schema can map an enum attribute to a schema.org URL with `x-schema-org-enum`, and print a date attribute plus a time attribute as one ISO 8601 value in the site time zone with `x-schema-org-datetime`. A cancelled event prints `"eventStatus": "https://schema.org/EventCancelled"`, and a value with no mapping prints nothing. `jsonld_validate` reports mappings the generator would ignore.
- **Compatibility.** Additive. Schemas without the new keys print as before, and the `schema_org_type` allowed list is unchanged.
- **Migration.** None. **Rollback floor:** unchanged. An older binary ignores the keys and prints the stored value.

## v1.4.6: list, read and restore entry versions over MCP

- **What.** Three MCP tools. `entities_versions` (`read:entities`) lists an entry's stored versions, newest first, with the version number, `created_at`, `changed_by` (a display name, never an email address) and `change_summary`, paged with `page` and `limit` (default 20, max 100). `entities_version_get` (`read:entities`) returns one version's `attributes` exactly as stored, `page_doc` included. `entities_restore` (`write:entities`) restores through the same service as `POST /api/v1/entities/{id}/restore/{version}`; an optional `expected_version` that is stale answers `conflict:` and stores nothing. Review and a registered publishing policy apply as they do on REST, so a held restore answers `pending_review`. A restore made over MCP is stored with the summary `[mcp:<key name>] Restored from version N`. See [Versions and restore](MCP.md#versions-and-restore).
- **Compatibility.** Additive. REST and admin restores are unchanged.
- **Migration.** None. **Rollback floor:** unchanged.

## v1.4.6: query loop sorts and filters by an attribute

- **What.** A builder query loop can sort by one of the entry's own attributes (`order_by: {attr, dir}`) and filter on up to 3 attributes (`filters: [{attr, op, value}]`). Date attributes compare with today in the site time zone (`from_today`, `before_today`, `next_days` N), numbers with `eq`, `lt`, `lte`, `gt`, `gte`, enums and text with `eq` and `ne`. A page whose loop uses a today-relative filter is cached only until the next local midnight. The inspector has "Sort by attribute" and "Filters" rows for From = Query, and the MCP `builder_*` tools accept the same props. See [Query loop](BUILDER.md).
- **Compatibility.** Additive. Top-level attribute keys only; dates are compared as `YYYY-MM-DD`. A static export freezes a today-relative loop at export time.
- **Migration.** None. **Rollback floor:** an older binary refuses a builder doc that stores `order_by` or `filters`; remove them before rolling back.

## v1.4.6: write-only plugin settings encrypted at rest

- **What.** Plugin settings marked `"writeOnly": true` are sealed at rest with the same encryption core uses for its own secrets (AES-256-GCM, key derived from the server secret). Existing plain values are sealed once at boot; the log reports only counts. Plugins still read the plain value with `settings.get`. If a sealed value cannot be opened, for example after restoring a backup on a server with a different secret, the plugin sees the setting as unset and the plugin's Settings tab asks for the value again in the field itself.
- **Compatibility.** No change for plugins. `hatamoto export` never contained plugin settings and still does not; backups carry the sealed form. Changing the server secret means entering write-only plugin settings again.
- **Migration.** None (values are sealed inside the existing column). **Rollback floor:** an older binary hands the sealed string to the plugin as the value; after a rollback, enter the write-only settings again (see [Upgrades](UPGRADES.md)).

## v1.4.6: standing approvals on dashed content types (SDK 0.27.1)

- **Plugin authors.** `standing_approval.schemas` and `standing_approval.create.schemas` now accept content type slugs with dashes (such as `calendar-event`, at most 40 bytes) as well as identifiers (such as `calendar_event`, accepted before). `fields` still take identifiers. Every manifest valid under SDK 0.27.0 stays valid, and an exact `0.27.0` range still loads.
- **Compatibility.** Additive. A host before this change refuses a manifest that names a dashed slug, so a plugin that does declares `sdk` `^0.27.1`.
- **Migration.** None. **Rollback floor:** unchanged, but a plugin that declares `^0.27.1` is refused as incompatible by an older binary, so rolling back stops it from loading.

## v1.4.5: render.page page_query and page_path_prefixes (SDK 0.27)

- **Plugin authors.** A `render.page` plugin can declare `page_query` (up to 16 query keys, for example `p`): the payload's `query` then holds the first value of each declared key present, and a value over 256 bytes is dropped. Values are passed as received, so escape them on output. It can also declare `page_path_prefixes` (up to 8, for example `/item/`): the filter runs for every page under a prefix (`/item/<x>`, not `/item`), and a plugin that declares only prefixes is not called elsewhere. `/` and prefixes whose first segment core serves are refused at load and install.
- **Page cache.** Pages under a declared prefix are private, uncached and per visitor, like `page_paths`. The query never changes which pages are filtered or cached. A URL under a prefix that resolves to no page is a 404 rendered afresh on every request; it does not call the plugin.
- **Compatibility.** Additive. A host before this change ignores both fields: it passes no query, and a plugin that declares only `page_path_prefixes` is called on every page there (site-wide, uncached). Declare `sdk` `^0.27` to rely on them.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.4: conditional writes (If-Match) and a restore race fix

- **What.** `GET /api/v1/entities/{id}` and every successful entity update, status change and restore (`PUT`/`PATCH`, `PATCH .../status`, `POST .../restore/{version}`) return the attribute (content) version as the `ETag`. An optional `If-Match` on those writes (one strong tag, or `*`) applies the change only while the version still matches; otherwise nothing is written and the answer is `412` with `current_version` and the current `ETag`. A list or a malformed value is `400`. After compression the tag may arrive weakened as `W/"9"`; send it back exactly as received and it is read as version 9. The version tracks the attribute (content) version: changes to the name, slug, locale, the separate `metadata` column, parent, byline and status do not advance it, so two such changes made with the same tag can both succeed. MCP `entities_update`, `entities_publish` and `entities_unpublish` take an optional `version`; a stale one is refused with `conflict: stale version X; current version is Y (re-read with entities_get)`. The comparison is atomic with the write. See [Edit safely when several programs write](site/admin/users-and-api-keys.md#edit-safely-when-several-programs-write).
- **Changed.** On these routes a list or malformed `If-Match` now answers `400`; it used to be ignored. `If-Match` on `DELETE` is still ignored, and creating an entry sets no `ETag`.
- **Fix.** Restoring a version no longer overwrites an edit stored while the restore ran. REST answers `409` with `current_version` (`412` when a stale `If-Match` was sent) and the admin shows a message on the versions page.
- **Docs.** The MCP builder note that the version check and the write are not one atomic step was wrong; the check was already atomic.
- **Default.** `If-Match` and `version` are optional: clients that send neither behave as before, except for the restore conflict above. Migration: none. **Rollback floor:** none.

## v1.4.3: llms.txt site summary and llms-full.txt

- **What.** `/llms.txt` is now a plain-words summary of the site in the llmstxt.org shape: the site name, a one-line summary, a short details paragraph (location, contact, opening hours), then lists of Key pages, Pages, one list per other content type, Posts and People, and an Optional list with the knowledge graph, sitemap, posts feed and full text. It is one file; on a site with several public locales each extra locale adds its own sections, titled with the locale name. A new `/llms-full.txt` holds the Markdown text of every listed page, in the same order, up to a size cap (2 MB by default); when pages do not fit, the file ends with a line that says how many were left out. Both files leave out pages that opted out, noindex entries and types, drafts, private people and anything the sitemap leaves out. A new tab, Settings > SEO > AI files ("Files for AI tools"), has a switch for each file, a summary override, the number of posts listed and a read-only view of when each file last changed. See [Robots, llms.txt and AI crawlers](site/ai-seo/robots-llms.md#llmstxt).
- **Freshness.** Both files are built on demand and kept in the render cache, which every content or settings change clears, so the next fetch after a change builds a new file. The header is `Cache-Control: public, max-age=300, s-maxage=300` (it was one hour), so a shared cache may show the old file for up to five minutes. "Recently changed" and "Last updated" on the AI files tab move when the file is next built, not at the moment of the edit.
- **Default.** Both files on, the newest 20 posts per locale in `llms.txt`, a 2 MB cap on `llms-full.txt`. A switched-off file answers 404 and the static export skips it. The new `ai_files` section of the SEO API (`GET|PATCH /api/v1/settings/seo`, MCP `seo_get` and `seo_update`) holds `llms_off`, `full_off`, `summary`, `posts` and `full_cap_kb`; the cap can be set there only.
- **Migration.** New table `hatamoto_ai_files_state` (`202611251200`), added by `hatamoto migrate`; expand-only. **Rollback floor:** none. An older binary ignores the table and the `ai_files` key, serves the old `llms.txt` and answers 404 for `llms-full.txt`.

## v1.4.2: database pool for compiled-in modules

- **What.** A new public Go package, `module/db`, gives a wrapper module core's database pool with `db.Pool()` in `serve` and in module commands, so a module no longer needs its own connection. Before the database opens, and in other commands, it returns `db.ErrNotReady`. See [Plugin API](PLUGIN_API.md#go-module-extension-points).
- **Default.** A standard build calls nothing and behaves as before. Migration: none.

## v1.4.2: agent publishing policy (compiled-in modules)

- **What.** A wrapper module can register an agent publishing policy with `agentpolicy.Register`. For a write made with an API key (REST and MCP) that publishes, schedules, restores or edits live content, unpublishes or archives it, edits a reusable block, theme part or person, or inserts a link into a published entry, the policy answers allow, require review or deny. People are not asked. See [ADR 0016](adr/0016-agent-publishing-policy.md) and [Plugin API](PLUGIN_API.md#go-module-extension-points).
- **Outcomes.** Require review stages the change even when the site's review switch is off: REST answers `202` and MCP returns `pending_review`, as for any staged change, and, when only the policy held it, it is recorded with the requester `api-key:<key id>` so the key's creator may approve it (a change the site's own rule held keeps the creator as requester). A key needs `write:entities` and a creator role that may request review, so a Contributor's key may stage a publish of its own entry, as a Contributor may. Deny refuses the write: REST `403` with the reason, MCP an error with it, and one `agent_policy.deny` audit row. The site's own review rule still applies and the stricter answer wins. A policy that errors, panics or returns an empty decision refuses the write.
- **Changes.** `agentpolicy.Changes(ctx, keyID, since)` lists what a key changed from the audit log, oldest first, up to 1000 rows per call; a change a person approved is attributed to that person. It works in `serve` only.
- **Not covered yet.** Creating drafts, media, menus, redirects, terms and settings. Unpublish, archive and the edit of a block, theme part or person cannot be staged, so a Require review answer refuses them. An API key cannot delete entities, so delete is not asked. A staged agent change is decided where other review changes are decided; there is no screen for it yet.
- **Default.** With no policy registered nothing changes. Migration: none.

## v1.4.2: one review step for changes to published content

- **Review switch.** The site has a review switch, off by default, stored in one new column. Owners turn it on in Settings > Content > Entity models > Review. With it off, and with no review policy registered, every write behaves as before.
- **Who waits.** With the switch on, an Author's, Editor's or Contributor's publish, schedule, restore, or edit of a published entry is staged as one change waiting for review instead of being written; the live entry and the public page do not change. One change waits per entry: the same person sending again replaces their waiting change, and another person's change to the entry is refused (unless it was sent back, which a new change replaces) with "<Name>'s change to this entry is waiting for review." Owners and Reviewers publish directly. A registered review policy may decide otherwise. A reviewer approves (the change is published) or sends it back with a comment; nobody can decide their own change, whatever their role. The requester gets a "Review decision" mail. Blocks and theme parts are not held. Three new actions carry the rules: `entity.review.bypass`, `entity.review.request` and `entity.review.decide`.
- **Where.** The REST API answers `202` with `{"status":"pending_review","changeset_id":N}` for `PUT` and `PATCH /api/v1/entities/{id}`, `PATCH .../status` and version restore. MCP `entities_update` and `entities_publish` return `{"status":"pending_review","changeset_id":N}`. `hatamoto entity publish --as EMAIL` prints "Sent for review (change N). It goes live when a reviewer approves it." and exits 0. A key made by a Contributor still cannot publish: its request is refused before the review step, as before.
- **Admin.** Settings > Content > Entity models has a Review tab with the switch. For someone who waits, the classic form, the blog editor and the builder offer "Send for review" and show "Waiting for review since ..." until a decision, or the reviewer's comment when it was sent back. Review in the sidebar (owners, editors and reviewers, with the number waiting) lists the changes; a change's page shows the difference and a Preview, with "Approve and publish" and "Send back" (comment required). The requester can withdraw a change. The audit log and email log label the review steps. With the switch off, no screen changes apart from the Review tab.
- **Takeover.** Publishing a reviewed change to an entry a plugin owns takes it over and writes an `entity.take_over` audit row.
- **Compiled-in modules.** `review.Edit` has two new fields, `RequesterRole` and `Bypass`. With no policy registered the default now stages nothing when `Bypass` is true; a registered policy sees both and may ignore `Bypass`. See [ADR 0011](adr/0011-review-policy.md).
- **Database read failure.** The switch is read from the database on every person write to live content (one extra query). If that read fails and the server's cached settings, at most 60 s old, say review is off, the write is treated as review off and a warning is logged (`siteconfig`, with the error). So for up to 60 s after review is turned on in another process or by the CLI, a failed read there lets a write through directly. With no fresh cached copy, or one that says on, the write is refused.
- **Publication time cap.** A changeset item that sets an entry to published without a `published_at`, landing on a draft or scheduled entry with a future date, now publishes at the current time instead of keeping the future date. This also applies to plugin changesets going live, not only to reviewed changes; an item that sends `published_at` keeps it.
- **Authorizers.** An authorizer registered by a wrapper module must answer the three new actions `entity.review.bypass`, `entity.review.request` and `entity.review.decide`; an authorizer that errors on an unknown action refuses the write when the review switch is on.
- **Migration.** One column, `review_enabled` on `hatamoto_site_config` (expand only). **Rollback floor: this release.** The previous release ignores the review switch, so rolling back turns review off without notice and people's changes to published entries are written directly. Waiting changes stay staged.

## v1.4.2: built-in roles

- **Roles.** Four built-in roles: Author, Contributor, Reviewer and Read-only. Read-only users can see the admin and change nothing (admin, REST API, MCP). Author creates and edits, publishes, unpublishes, deletes and restores their own entries. Contributor creates and edits, deletes and restores their own drafts and never publishes, also not by scheduling. Reviewer edits, publishes, unpublishes and restores any entry but cannot create or delete. All three upload media and change or delete only media they uploaded. Own means the user who created the entry; entries without a known creator are changed only by owners, editors and reviewers. `hatamoto entity ... --as EMAIL` applies that user's role. Invite or create them in Settings > Users or with `hatamoto user create --role`. New roles never see plugin pages, and an API key acts with at most its creator's current role.
- **Compiled-in authorizers.** `authz.Object` has two new fields, `CreatedBy` and `Status`. A new action, `content.write`, guards the content screens and routes, so an authorizer that does not delegate to `Default` must answer it or owners and editors lose content writes. Content routes no longer ask `site.write`, so a policy that denies `site.write` to freeze writes must deny `content.write` as well. The entity service now asks `entity.create`, `entity.update`, `entity.publish`, `entity.unpublish`, `entity.delete` and `entity.version.restore` with the entry's Object for every caller, owners included, from the admin, REST API, MCP and `--as`; a strict allow-list authorizer must answer them or it refuses owners.
- **Migration.** Widens the user and invite role checks (expand only). Do not roll back below this release once a user has one of the new roles.

## v1.4.2: LTS update channel

- **Updates.** A fourth update channel, `lts`, for long-term support lines: security fixes only, for 18 months, on one long-term support line per major version. Choose it only while the server runs an LTS version: on any other version, or while no LTS line exists, it gets no updates at all, not even security fixes. Choose it in Settings > Updates or with `HATAMOTO_UPDATE_CHANNEL=lts`. Older binaries ignore `lts` with a warning.
- **Release process.** LTS branches `lts/vX.Y` are cut from a minor on stable; fixes are cherry-picked and built and signed like any release.
- **Docs.** [Release process](site/migrate-contribute/release-process.md), [Upgrades](UPGRADES.md).
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: routes, jobs and mail for compiled-in modules

- **Wrapper modules.** Three new public Go packages let a module that calls `app.Main` register, from an `init` function: an HTTP handler under its own public prefix (`module/route`), a recurring job that runs about once per interval across all servers sharing the database (`module/job`), and mail to the owners or to one user through core's mail path (`module/mail`). A standard build registers nothing and behaves as before.
- **Routes.** Core applies its sign-in rate limit and a body cap and does no authentication; the module checks its callers. Prefixes core serves are refused, and `serve` exits at boot when a prefix collides with the admin address, the API prefix or a scanner probe path.
- **Jobs.** Module jobs appear on the Jobs screen as "Module: <module> > <job>" and honour `WORKER_DISABLE_JOBS`.
- **Mail.** Module mail is written to the email log with the kind `module` and is suppressed in staging mode like other mail.
- **Docs.** [ADR 0012](adr/0012-module-runtime-hooks.md), the "Go module extension points" section in [Plugin API](PLUGIN_API.md), [Security model](SECURITY_MODEL.md) and [Staging](STAGING.md).
- **Migration.** New table `hatamoto_job_claims` (`202611221100`), expand-only. Rollback floor: unchanged.

## v1.4.2: single sign-on with OpenID Connect

- **Sign-in.** Single sign-on with OpenID Connect (Microsoft Entra ID, Okta, Google Workspace and others) in Settings > Sign-in; off by default. People are created on first sign-in under the owner's rules: verified email, allowed domains, default role, and an optional switch to link an existing account by email. Every sign-in outcome is written to the audit log.
- **Extension point.** A provider may implement `ProviderAvailability` to hide itself while it is off, and an error may carry an `AuditReason`. Both are additive; see [ADR 0010](adr/0010-sign-in-providers.md).
- **Dependencies.** `github.com/coreos/go-oidc/v3` (new, direct), `golang.org/x/oauth2` (now direct) and `github.com/go-jose/go-jose/v4` (indirect).
- **Docs.** [Single sign-on](SSO.md).
- **Migration.** One new table, `hatamoto_signin_oidc`, added by `hatamoto migrate`; the previous release never reads it. Rollback floor: unchanged, but a person created by single sign-on has no password; see [ADR 0010](adr/0010-sign-in-providers.md) before rolling back.

## v1.4.2: the audit log records sign-ins, user, key and settings changes and every content write

- **Admin.** The audit log also lists sign-ins, failed sign-ins (the typed address only as a keyed hash), sign-outs, user, invite and API key changes, settings saves (changed field names, never values), webhook, content type, template and link rule changes, and term, menu, redirect and media changes. Autosaves, forms, people and connection tests are not recorded.
- **API.** Entity writes with an API key or a session are recorded with the key or the user as actor, in the same transaction as the change. Term, menu, redirect and media writes are recorded too.
- **MCP.** Write tools add the same rows (kind `api_key`, the key id). `hatamoto_mcp_audit` is unchanged.
- **CLI.** `entity create|publish|unpublish`, `redirect create|delete`, `user create`, `user reset-password` and applied `media sweep` / `media adopt` are recorded as `cli` or the `--as` user.
- **Scheduler.** A scheduled publish is recorded as `entity.publish_scheduled` by "system (scheduler)", in the same transaction as the promotion.
- **Changed.** Admin entity saves are now recorded in the same transaction (rows keep their shape). A registered audit sink can refuse a row, which fails that write; a save followed by a publish is two writes, so a refused publish leaves the saved content in place. CLI key creation is now recorded as `api_key.created` on `api_key:<id>` (was `apikey.create` on `apikey:<id>`); older rows keep their name.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: searchable audit log

- **Admin.** The Audit log searches and filters by text, source, actor, action and date range, shows a Source and a Result column, and pages with an Older button that never repeats or skips a row. A search always covers a date range (30 days by default, 366 at most).
- **Agent calls.** Agent (MCP) tool calls appear in the same list as source Agent, with the key name as who. A refused call shows "Refused". Arguments are searched; only the target taken from them (slug, path, id or name) is shown.
- **Retention.** Owners choose how long entries are kept on Audit log, Keep entries for: admin entries (1 year by default) and agent calls (90 days by default), from 90 days to 3 years. If the saved period cannot be read, the cleanup skips the audit tables for that run. Saving is recorded as `audit.retention`.
- **Unchanged.** The Overview Activity card, what is written to either audit table, and the default retention.
- **Migration.** Two columns on `hatamoto_site_config` with defaults and two indexes on `hatamoto_mcp_audit`. Expand only. Rollback floor: unchanged, an older release ignores them, but it prunes at the old fixed periods (1 year for admin entries, 90 days for agent calls), so entries kept longer than that are removed at its next cleanup.

## v1.4.2: module extension points (commands, migrations, secrets, services)

- **Wrapper modules.** New public Go packages let a module that calls `app.Main` register, from an `init` function: a CLI command (`module/cli`), its own database migrations (`module/migrate`), sealed secrets under its own key domain (`module/secret`) and a background service that runs in `serve` (`module/service`). A standard build registers nothing and behaves as before: same help text, same `migrate status`, same schema.
- **Migrations.** Module migrations run after core's, in `serve` and `hatamoto migrate`, and are recorded in `module_<name>_goose_db_version`, never in `goose_db_version`. A failed module migration is logged and does not stop `serve`, but `hatamoto migrate` exits non-zero. Once a module registers, `hatamoto migrate status` adds a `module <name>` section per module. Module tables stay after a downgrade.
- **Docs.** [ADR 0007](adr/0007-module-extension-points.md), a "Go module extension points" section in [Plugin API](PLUGIN_API.md) and module commands in [Command line](CLI.md).
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: owner-only Settings pages and banners for compiled-in modules

- **Modules.** A new public Go package, `hatamoto.dev/core/adminpages`, lets a wrapper module that calls `app.Main` add owner-only pages under Settings and owner banners at the top of the admin, from an `init` function. `adminpages/designcheck.Check` checks a module's templates against core's design rules in a test.
- **Unchanged.** A standard build registers nothing, so no page or banner appears and nothing else changes.
- **Docs.** [ADR 0008](adr/0008-module-admin-pages.md) has the compatibility rules.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: refused plugin templates listed at install, in plain words

- **Admin.** A plugin's page lists templates that are not registered as soon as the install, update or enable finishes, one plain sentence each. The 256 KiB output limit is named as its own reason instead of a scripts stop.
- **API.** `templates_refused` in `GET /api/v1/plugins` keeps its shape. It is filled right after install, and also lists output-limit stops (additive).
- **Fixes.** The list no longer briefly shows a plugin that was just removed, and a theme check or preview no longer changes it.
- **Unchanged.** Installs are never blocked by a refused template; the template rules and the 256 KiB cap are the same.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: release records can carry another edition's builds

- **Records.** A release record may carry `editions`: per edition name, then platform, the same `sha256` and `size` as `artifacts`. It is omitted when empty, so records of the default build are unchanged, and older releases ignore it. The release tooling adds it when `dist/` holds all four builds of an edition, checks it in `verify --dir`, and `publish-release.sh` uploads exactly the files the signed record names.
- **Updates.** A build of another edition installs only its own edition's binary and refuses a release that has none. The default build never takes an edition's binary.
- **CLI.** `version --json` adds `edition`.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: audit sink

- **Audit sink.** A new public Go package, `hatamoto.dev/core/audit`, lets a wrapper module that calls `app.Main` register one sink from an `init` function and call `audit.Record` inside its own transaction. The sink sees the events core writes to the audit log (not MCP tool calls). A changeset publish and signing everyone out call it inside their transaction, so a sink that returns an error rolls the change back; every other writer calls it after the change committed and only logs a sink error. A standard build registers nothing and behaves as before. See [ADR 0009](adr/0009-audit-sink.md).
- **Audit log.** `hatamoto_admin_audit` gains the actor kind, an API key id (not filled yet), the request address, user agent and request id, and a result. Existing rows keep an empty actor kind. A changeset publish is now one row, not up to three, and its actor is the user's email.
- **Migration.** Six new columns with defaults and three indexes on `hatamoto_admin_audit`. Expand only; the index builds briefly block writes to the table. Rollback floor: unchanged, an older release still writes the table.

## v1.4.2: sign-in providers

- **Sign-in providers.** A new public Go package, `hatamoto.dev/core/auth`, lets a wrapper module that calls `app.Main` register sign-in providers and one sign-in policy from an `init` function, and gives it a provisioning API for users and linked identities. Provider sign-in ends in the same session code as a password sign-in, so the access end date, the lockout, the sign-in policy and the second step apply. A registered policy that errors refuses the sign-in. See [ADR 0010](adr/0010-sign-in-providers.md).
- **Login page.** Each registered provider shows as a "Continue with <name>" button; the routes are `<admin>/login/provider/<id>/start` and `/callback`. A standard build registers nothing and nothing changes.
- **Users without a password.** The user store accepts a user with no password. Such a user signs in through a provider, a passkey or a password-set link.
- **Migration.** One new table, `hatamoto_user_identities`. Expand only. Rollback floor: the schema is unchanged, but a user created without a password is stored with a NULL password hash that the previous release cannot read. Roll back only while no such user exists, or after each has a password (`hatamoto user reset-password`).

## v1.4.2: review policy for human edits (off)

- **Review policy.** A new public Go package, `hatamoto.dev/core/review`, lets a wrapper module that calls `app.Main` register, from an `init` function, the review stages a human edit must pass before it is published. A standard build registers nothing and nothing changes: with the site's review switch off an edit has no stages, and with it on it has one stage, "Review", for the `reviewers` group (Owner, Editor and Reviewer). A policy that returns an error, or a stage without a name or group, holds the edit: it is never published.
- **Edits as changesets.** The changeset engine can stage a human edit as a changeset of kind `edit`. It records who asked and the stages, which publish needs approved in order. An edit never expires and the hourly sweeper leaves it alone; run changesets keep their 72 hour limit. A person may edit an object of any origin, so an edit skips the plugin ownership check. Nothing in the admin or the API stages an edit yet.
- **Docs.** [ADR 0011](adr/0011-review-policy.md).
- **Migration.** Three columns on `hatamoto_changesets` (`kind`, `requested_by`, `stages`, all with defaults) and one new table, `hatamoto_changeset_stage_decisions`. Expand only. Rollback floor: unchanged. Existing changesets stay plain run changesets.

## v1.4.2: run one site on several servers

- **Scheduled jobs.** With several servers on one database, housekeeping jobs and plugin cron jobs now run on one server per interval; the others skip that tick. A failed claim query runs the job anyway and logs a warning. A server that restarts skips its startup run of a claimed job that ran within its last lease.
- **Previews.** The one-time tickets behind the builder canvas, draft previews and plugin admin pages are kept in the database, so a ticket minted on one server opens on another. No sticky sessions are needed.
- **Cache purge.** `HATAMOTO_PURGE_URL` (with `HATAMOTO_PURGE_TOKEN` and `HATAMOTO_PURGE_ALLOW_PRIVATE`) makes the server send changed public URLs to a webhook, so an edge cache can drop them. `off` or unset sends nothing.
- **Wrapper modules.** A new public Go package, `hatamoto.dev/core/purge`, lets a module that calls `app.Main` register one purger from an `init` function. Each call is limited to 10 seconds.
- **Docs.** [Scaling](SCALING.md) and the operator pages describe the setup; ADR 0014 records the purge hook.
- **Migration.** One new table, `hatamoto_frame_tickets`, while scheduled jobs reuse `hatamoto_job_claims`; the change is expand only and the rollback floor is unchanged.

## v1.4.2: authorization interface

- **Authorization.** A new public Go package, `hatamoto.dev/core/authz`, lets a wrapper module that calls `app.Main` register an authorizer from an `init` function. It answers whether a signed-in user or an API key may perform a named action on an object. With nothing registered the answers equal today's owner, editor and API key rules. A registered authorizer replaces the default and can call `authz.Default()` for the rest; an error denies.
- **Unchanged.** No route, screen or tool asks it yet, so behaviour is identical.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: capability checks in screens and notifications

- **Authorization.** Screens, navigation, notification recipients and API key checks ask the authorization interface; with nothing registered the answers are unchanged.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: more time zones in the site settings

- **Time zone.** The list in the setup wizard and in Settings > General offered no zone for places whose clock follows its own rules, so their sites had to pick a neighbour that is an hour or more off for part of the year: Queensland and Darwin, Iran, Afghanistan, Nepal, Myanmar, Morocco, the Azores, Cape Verde, Venezuela and its neighbours on UTC-4, New Caledonia, Fiji and Tonga, and, since 1 November 2026 in the time zone data, British Columbia, Alberta and Manitoba. Each now has a zone of its own: `Australia/Brisbane`, `Australia/Darwin`, `Asia/Tehran`, `Asia/Kabul`, `Asia/Kathmandu`, `Asia/Yangon`, `Africa/Casablanca`, `Atlantic/Azores`, `Atlantic/Cape_Verde`, `America/Caracas`, `Pacific/Noumea`, `Pacific/Fiji`, `Pacific/Tongatapu`, `America/Vancouver`, `America/Edmonton` and `America/Winnipeg`.
- **Existing sites.** Nothing changes. A site keeps its zone; one on a neighbour's zone can switch to its own in Settings > General.
- **Migration.** None. Rollback floor: unchanged. An older release shows a newly listed zone as the current value, as it does any unlisted one.

## v1.4.2: the home page takes the site name at setup

- **Setup.** The server makes the home page on its first start, before the setup wizard asks for the site name, so the page was named after the default "My Hatamoto site". It kept that name after setup, and with it the page title and `og:title` of the home page; with **Start empty** the hero headline kept it too. Finishing the wizard now gives the untouched first-boot home page the site name, as its page name and as its headline. **Install starter content** now renames the page as well; it already rewrote the content.
- **Existing sites.** Nothing changes. A home page that is no longer the first-boot page is never touched, and a headline that was changed is kept.
- **Migration.** None. Rollback floor: unchanged.

## v1.4.2: comments data model (off)

- **Comments data model.** The tables and Go services for comments exist: storage, threads, trust levels, a blocklist, a safe-HTML formatter, and a comment-only spam decision. Nothing is wired to the server. Comments stay off; nothing is visible.
- **Docs.** [Comments](COMMENTS.md) has a developer section with the contracts.
- **Migration.** Six new tables (hatamoto_comments, hatamoto_commenters, hatamoto_comment_settings, hatamoto_comment_entities, hatamoto_comment_blocks, hatamoto_comment_form_tokens). Expand only. Rollback floor: unchanged.

## v1.4.0: edition package and site id

- **Editions.** A new public Go package, `hatamoto.dev/core/edition`, lets a wrapper module that calls `app.Main` register an edition name and a feature gate from an `init` function. A standard build registers nothing: the edition is `community` and every gated feature is off. A gate that errors denies.
- **CLI.** `hatamoto version` ends with the edition, for example `(community)`. `version --json` gained `edition` later (see "release records can carry another edition's builds").
- **Site id.** Each install gets a stable random id stored in the database (kept by a backup restore, not by content export/import). Hatamoto never sends it anywhere.
- **Migration.** One new table, `hatamoto_site_identity`, created with its single row. Expand only. Rollback floor: unchanged.

## v1.3.9: plugin templates refused by 1.3.8's range rule register again

- **Plugin templates.** Plugin templates refused by 1.3.8's range rule register again. A plugin section or partial may `range` over any value; every plugin loop draws on one budget of 100000 iterations per page render, enforced while the page renders. A render that reaches it stops the loop, is served but not cached, and logs "plugin template range budget exceeded" with the plugin and template (at most once a minute each). 1.3.7 had no cap on plugin loops, so a page whose plugin loops exceed 100000 iterations is now cut short, served uncached and marked degraded.
- **Admin.** A plugin's page lists, under Needs attention, every section or partial that is not registered and why; `GET /api/v1/plugins` returns the same list as `templates_refused`.
- **Unchanged.** The scripts, theme-name, structural markup, call-graph and range-depth rules and the 256 KiB sample-render cap.
- **Migration.** None. Rollback floor: unchanged.

## v1.3.9: render.page page_paths (SDK 0.24.0)

- **Plugin authors.** A plugin whose `render.page` filter only matters on a few pages can declare them in the new manifest field `page_paths` (up to 16 exact public request paths without a trailing slash, for example `/members` or `/account`; a locale-prefixed or alternate URL of the same content is not covered and is page-cached, so list every URL the filter must act on). The filter is then called only for those paths. A plugin that declares none behaves exactly as before: it is called on every page.
- **Page cache.** While any plugin handles `render.page` on every page, no page is shared-cached. Pages outside the declared paths of the plugins that declare them are page-cached and served with public `Cache-Control` again. Declared paths stay private, uncached and per visitor.
- **Compatibility.** Additive. An older host ignores `page_paths` and calls the filter on every page, so a plugin that keeps a lower `sdk` range must still check `p.Path` in its filter; declare `^0.24` to rely on the host doing the scoping. The host refuses a path it serves itself (for example `/admin`) at load and at install.
- **Migration.** None. Rollback floor: unchanged.

## v1.3.9: profile photo only for public profiles

- **Complete your profile.** The photo is needed only when **Show my public profile** is on. A user whose profile stays hidden completes the step with a name alone. The site already shows a person who is not public as a name only, with no photo.
- **Profile form.** The Photo field on Your profile and on Complete your profile no longer shows Required. It carries the hint "Needed for a public profile." Saving a public profile without a photo is refused with "Add a photo to show your public profile."
- **Existing users.** Nobody is newly sent to the step. A user with a hidden profile and no photo is let through.
- **Migration.** None. Rollback floor: unchanged. An older release sends users with a hidden profile and no photo back to the step.

## v1.3.9: plugin host limits, entities.filter permission and tag pack origin rule

- **Wasm modules.** The host now caps the total table entries a plugin module declares, and it refuses a module that repeats a section. Reference types are off when a module loads. Go `wasip1` guests are unaffected. A guest built with reference types must disable them (see PLUGIN_API.md). A plugin that is over a limit is not loaded after the upgrade; its status and the log name the reason.
- **Instantiation.** Instantiating a module is bounded by the start timeout (5 s) at load. Compiling is not part of that bound.
- **Plugin database.** Plugin database connections cap each server message at 4 MiB, and a result is judged by raw row size before it is decoded. A call that goes over fails with an error and the connection is replaced.
- **Migration.** None. Rollback floor: unchanged.
- **Permission.** New plugin permission `entities.filter` (SDK 0.23.0). A plugin's `entity.before_save` filter, which sees every page, post and draft as it is saved and can change or refuse the save, now runs only while the owner has granted it. The install prompt and the Permissions tab show it as a warning permission. A plugin that asks for it declares `^0.23`.
- **Existing plugins.** A plugin that was already installed and registers the filter keeps it: the first start of this version records the installed plugins (whatever their state), and each one is granted `entities.filter` once, when it is next loaded. The owner can revoke it on the plugin's Permissions tab. A plugin installed or updated afterwards needs the grant. If you roll back to an older release and upgrade again, plugins installed on the older release in between are not kept. An update that widens access or changes the signer clears the plugin's grants, including a kept `entities.filter`; its author must ship a manifest that asks for it. An update that newly asks for `entities.filter` needs the owner's confirmation, like other widened access (a plugin that already holds it, kept from before, is not asked again). This is not purely additive for plugins built for `^0.22` or older: their filter runs only with the grant.
- **Tag packs and updates.** Installed community and developer tag packs keep running but cannot be updated or reinstalled.
- **Tag packs.** A tag adds a third-party script to the public pages. Community and developer packages that carry tags are now refused at install and at update; first-party and self-built packages may carry them. Tag packs that are already installed keep working. The install prompt and the plugin directory say that a tag pack adds a script to your public pages.
- **Automatic updates.** A standing approval no longer lets a run link a page to a translation; such an item waits for review. Resending a link the page already has stays inside the approval.
- **Migration.** None. One reserved row in `hatamoto_plugin_grants` holds the snapshot of the installed plugins that have not been kept yet; a grant row is written for each plugin that is kept. Rollback floor: unchanged; an older release reads a stored `entities.filter` grant as an unknown permission only if a manifest lists it.

## v1.3.9: owner-only key scopes and registry index freshness

- **Scopes.** `read:seo`, `write:seo` and `write:terms` (also through `*`) now work only while the key's creator is an owner. Keys created by an editor, including `*` keys and keys made with `hatamoto apikey create --as <editor's email>`, lose them: REST answers 403 and MCP answers `forbidden`. Create a new key as an owner for integrations that need them.
- **Packages.** The server remembers the newest registry index time (`issued_at`) it has accepted for each registry URL and refuses an older signed index with "registry index is older than one already accepted". Re-sign the index with a current time to clear it.
- **Migration.** Adds the `hatamoto_registry_seen` table. Rollback floor: unchanged; an older release never reads it.

## v1.3.9: plugin markup URL attributes

- **Plugins.** In a plugin partial or section without `site.scripts`, a template action in a URL attribute (`href`, `src`, `action`, `formaction`, `poster`, `cite`, `data`, `background`, `xlink:href`) may no longer form part of the URL scheme. That covers `href="{{.X}}:y"`, `href="java{{.X}}:..."`, two actions before the first `/`, `?` or `#`, and a literal before an action that is not a scheme, like `href="post-{{.X}}"`. Such templates are not registered, and the plugin's admin page shows the reason. Grant `site.scripts`, or put a literal `/`, `?`, `#` or `http(s):`/`mailto:`/`tel:` prefix first. See `docs/PLUGIN_API.md`.
- **Migration.** None. Rollback floor: unchanged.

## v1.3.7: install stats always detailed

- **Setup.** The wizard no longer has a Stats step. It has seven screens: Your account, Admin address, Your site, Email, Look, Content and Done.
- **Settings.** Settings > Updates has one switch, **Share usage stats with Hatamoto**, on by default. Install stats are on (the Detailed report) or off. The Basic level is gone, and so is **Reset ID**: turn stats off and on again for a new ID. The one-time notice now reads "Hatamoto shares usage stats (version, site address, plugins, theme, error counts)." with Change in Settings and Got it. `HATAMOTO_TELEMETRY=off` still turns stats off for good.
- **Report.** The Detailed body gains a `host` key: the public site domain, lower-case, no port. It is left out for localhost, IP addresses and `.local`, `.internal` or `.localhost` names. No machine hostname or IP address is collected.
- **Notice.** Existing installs with stats on see the reworded notice once.
- **Migration.** Data-only: installs on Basic move to Detailed; Off stays Off. Rollback floor: unchanged; an older release reads the same level values.

## v1.3.4: read:forms API-key scope

- **Scopes.** New API key scope `read:forms`. Existing keys do not gain it, except `*` keys, which allow everything and so can now read form submissions, which hold visitors' personal data (answers, IP address, browser, and the page and referrer they came from). Review any `*` key before you upgrade. The admin key form lists it as **Read forms**.
- **REST.** `GET /api/v1/forms`, `GET /api/v1/forms/{id}` and `GET /api/v1/forms/{id}/submissions` (paged with `limit` and `offset`, newest first) accept the key. Reading one submission by id, and every write, stay closed to keys.
- **Migration.** None. Rollback floor: unchanged. An older release still accepts a key that carries `read:forms`, but the scope grants nothing there, so the forms routes answer 403, and updating that key's scopes over REST is refused until the scope is removed.

## v1.3.3: Locale-aware links, locale names and locale-rooted breadcrumbs

- **Breadcrumbs.** On multi-locale sites, pages of a locale served under a prefix now show the locale name as the first breadcrumb instead of Home; the default locale served without a prefix is unchanged. No setting. The BreadcrumbList JSON-LD lists the same crumbs. A saved home label does not apply on those pages.
- **Themes.** New template func `localeURL`: `{{ localeURL . "/contact" }}` prefixes the page's locale segment onto a site-relative path (`/fr/contact`) and leaves absolute URLs, anchors, `mailto:`/`tel:`, already prefixed and shared paths alone. New data: `.LocaleName` on the page and `.Name` on each `.Alternates` item. All additive; nothing is renamed.
- **Setting.** Settings > Locales has **Keep visitors in their locale** (`visitor_entry.keep_locale` over REST), off by default. When on, `url`-type section fields get the page's locale prefix at render time; stored content is untouched, and rich text and builder-page nodes are not rewritten. With it off the rendered pages are byte-identical.
- **Migration.** None. The setting lives in the existing `visitor_entry` JSON. Rollback floor: unchanged; an older release ignores the new key.

## v1.3.3: Visitors of / land in their own locale

- **Visitor entry.** Settings > Locales has a **Visitor entry** panel for sites with two or more locales. Turn on **Send visitors of / to their locale** and `/`, and any entry paths you list, answer `302` to the visitor's locale: the saved choice first, then the country from the CDN header (`CF-IPCountry` or `CloudFront-Viewer-Country`) matched against the new per-locale **Countries**, then the default locale. The response is never shared-cacheable. An optional old cookie name is read when the visitor has no saved choice.
- **Switcher.** `GET /locale?l=<segment>&to=<path>` saves the choice in the `hm_locale` cookie and redirects to a same-site path under that locale. The segment `locale` is now reserved: a locale cannot take it, a plugin cannot declare `/locale` in `redirect_paths`, and a page with the slug `locale` on a multi-locale site is shadowed by the switcher.
- **REST.** `GET` and `PATCH /api/v1/settings/site` gain `visitor_entry` (`enabled`, `paths`, `legacy_cookie`), and each locale entry gains `countries`. Both are additive; existing fields are unchanged.
- **Nothing changes until the setting is on.** With it off, and on a one-locale site, there is no redirect and no new header; stored locales stay as they were.
- **Migration.** Adds the `visitor_entry` column (default `{}`) to `hatamoto_site_config`. Rollback floor: unchanged; an older release ignores the column and the countries.

## v1.3.2: plugin camera on the admin page

- **Camera.** A plugin whose manifest declares `"ui": {"allow": ["camera"]}` can ask for one photo with `hatamoto.camera.capture()`. Core opens its own capture dialog on the admin page, the person clicks **Capture**, and the page gets one JPEG (at most 1280 px, about 1 MB) or `cancelled`, `denied` or `unavailable`. The owner ticks the camera switch on the install prompt or the plugin's Permissions tab; it is off by default, kept on update and revoked on uninstall. The page's sandbox and CSP are unchanged, and the camera policy is sent only on granted plugin pages.
- **SDK.** `hatamoto.dev/sdk` 0.22.2 adds `ui.allow` and the `ui.allow:camera` grant. A plugin that relies on it declares `^0.22.2`; an older host ignores it.
- **Migration.** None. Rollback floor: unchanged; an older release ignores `ui.allow` and the extra grant string.

## v1.3.2: Per-plugin mail quota

- **Owner-set limit.** The owner sets how many recipients a plugin may email per hour (default 360, which is the previous 6 a minute; 1 to 3600) on the plugin's Permissions tab, for a plugin that declares `mail.send`. Saving is audited and applies at once, without a restart. The plugin cannot change it.
- **SDK.** `hatamoto.dev/sdk` 0.22.1: `permissions()` returns `mail: {recipients_per_hour}` for a plugin granted `mail.send`; a refused send reads "mail quota (N recipients per hour) reached".
- **Migration.** Adds the nullable `mail_per_hour` column to `hatamoto_plugin_grants` (NULL means 360). Rollback floor: unchanged; an older release ignores the column and uses its fixed limit.

## v1.3.1: Detailed install stats by default

- **On by default.** A new install, and an existing one whose owner was never asked, sends the Detailed [install stats](site/operate/install-stats.md) once setup is finished. Release builds only: development builds and public demos send nothing.
- **Setup wizard.** The Stats step now preselects Detailed.
- **One-time notice.** The owner sees "Hatamoto now shares detailed install stats (version, plugins, theme, error counts)" with **Change in Settings** and **Got it**. **Got it**, or choosing any level, ends it.
- **Choices are kept.** An owner who chose Off or Basic is never changed. `HATAMOTO_TELEMETRY=off` still rules everything out: nothing is sent, no default is written, and the step and notice are left out.
- **Migration.** Adds the `default_notice_pending` column to `hatamoto_install_stats`. Rollback floor: unchanged; an older release reads a defaulted install as an owner who chose Detailed and keeps sending.

## v1.3.2: SDK 0.22.0, standing approval create

- **Create rule.** A cron run's `standing_approval` can add `create: {schemas, max_per_hour}` (1 to 100 an hour, separate from the update cap) so the approved run also publishes new entries of those schemas by itself, through the normal entity path. Anything else still waits for review, and a changeset that mixes a create with something outside the rule waits as a whole. The approval screen shows the extra line, the daily summary lists new entries in their own section, and adding or changing `create` voids an existing approval. A rule without `create` behaves as before. A plugin that declares it needs `^0.22`; an older host ignores it and creates wait for review.
- **SDK.** `hatamoto.dev/sdk` 0.22.0 adds the optional `create` on `standing_approval`; `CompatibleWith` now ends at `0.21.0`.
- **Migration.** None. Rollback floor: unchanged; a plugin that declares `^0.22` loads only on a server that serves SDK 0.22.

## v1.2.0: Detailed install stats

- **Three levels.** Install stats now have Off, Basic and Detailed, chosen with a radio group in the setup wizard, the owner banner and Settings > Updates. The "what is sent" preview is gone from the admin: a **What is collected** link opens the [Install stats](site/operate/install-stats.md) page, which lists what each level sends.
- **Basic is unchanged.** An install that opted in before sends exactly the same three keys and stays on Basic until an owner chooses Detailed. Owners on Basic are offered Detailed once in a banner, and **Dismiss** ends the offer.
- **Detailed.** Adds the platform, Postgres major version, install age bucket, the active theme, first-party and registry plugins by name (a count for the rest) and counts of panics, server errors, theme render errors, plugin errors, failed or rolled-back updates and failed migrations. Counts only, never messages.
- **Version change.** A new version is reported at the next hourly check instead of waiting 20 hours.
- **Operator override.** `HATAMOTO_TELEMETRY=off` rules out both levels.
- **Migration.** Adds the stats level, last reported version and health counts to the install stats row. Rollback floor: unchanged; an older release reads Basic and Detailed as the old opt-in and keeps sending its three keys.

## v1.2.0: Compact density

- **Display setting.** Your profile has a new Display card where you choose Comfortable or Compact. Compact shows about 10% more on screen (sidebar, navigation, tables, cards and controls are about 10% smaller), and text never goes below 11px. The choice is remembered in a cookie, so it applies to this browser only.
- **Default unchanged.** Comfortable stays the default and looks exactly as before until someone opts in.
- **Migration.** None. Rollback floor: unchanged.

## v1.2.0: Media in object storage

- **Object storage.** `MEDIA_STORAGE=s3` with `HATAMOTO_MEDIA_S3_ENDPOINT`, `_REGION`, `_BUCKET`, `_PREFIX`, `_ACCESS_KEY` and `_SECRET_KEY` keeps the media library's bytes in an S3-compatible bucket. Upload, replace, delete, variants, rebuild, folders, usage and the plugin media functions work on it, nothing is written under `MEDIA_UPLOAD_DIR`, and `/media/...` addresses are unchanged: the server serves each file from the bucket with the object's ETag and the same `Cache-Control` as before. The default, `local`, is unchanged.
- **Start and failures.** `serve` refuses to start on missing or invalid object storage settings, but not on an unreachable bucket: pages render, and uploads and `/media` requests fail with an error (`502` for a served file) and a log line. Owners see a Media storage row on the dashboard's Site health card.
- **Migrate.** `hatamoto media migrate --to s3|local [--dry-run]` copies the library between local disk and the bucket, verifies every file by sha256, resumes after a stop and never deletes the source.
- **Backups.** With object storage, a backup holds `media-manifest.json` (object name, size, sha256) instead of the bytes; `hatamoto backup create --with-media` copies the bytes too. Restore checks the manifest against the bucket and reports missing or differing objects as warnings without stopping the restore. Export and import read and write media through the same storage.
- **Quota.** The total-size quota counts local disk only; it does not apply to object storage.
- **Migration.** None. Rollback floor: unchanged for sites on local disk, but raised for a site that switched to `MEDIA_STORAGE=s3`. A release without this feature ignores `MEDIA_STORAGE` and reads `MEDIA_UPLOAD_DIR` only, so it starts normally and serves no media (every `/media/...` address answers 404), and an automatic rollback does the same. Before you roll back, run `hatamoto media migrate --to local` and unset `MEDIA_STORAGE`. A backup taken on object storage carries manifest version 2, which a release without this feature refuses to restore; backups of a local site are unchanged.

## v1.1.0: Share tab and forms list

- **Share tab.** A form's Share tab now lists the pages that use it (with views, submissions and conversion per page over 30 days), and gives the shortcode, the hosted link, the endpoint and generated HTML, each with Copy. A theme part or block is named by its area, not a path.
- **Shortcode.** `[form slug="..."]` in rich text (a widget, a schema rich text field or `body`) shows the form. A Paused, Archived or unknown form shows nothing to visitors.
- **Hosted page.** `/f/{slug}` serves an Active form in the theme with noindex; Paused, Archived or unknown forms get the themed 404. An entity or redirect at a path under `/f/` takes precedence. `f` is now reserved as an admin address. An existing `PUBLIC_API_PREFIX` that starts with `/f/` (for example `/f/v1`) still boots and serves the API; only its exact path `/f/v1` is no longer available as a form slug.
- **Forms list.** A stat strip, a 14 day sparkline, an unread button and a "Used on" cell per form, and the five latest submissions. The tabs row is gone from the list; owners reach Spam protection from a button.
- **Templates.** New form offers six templates and opens a dialog. A new form starts Paused.
- **Migration.** None. Rollback floor: unchanged.

## v1.1.0: Submissions tab

- **One place for submissions.** A form's Submissions tab now has stat cards (new, total, last 30 days, conversion), search across the answers, a status filter, bulk actions (mark read, spam, delete) and a drawer that shows one submission, with Reply, Mark as spam, Mark unread, Delete, Archive and Forward by email. Opening a new submission marks it read; `j` and `k` move between rows and `Esc` closes the drawer. Export CSV honours the search and the filter.
- **Conversion.** Submissions divided by the visits that landed on the pages the form was sent from, over the last 30 days. It is not every page view, and shows "Not available" without analytics or visits.
- **Old addresses redirect.** The old submission list and detail pages are gone. `<admin>/forms/submissions` and `<admin>/forms/submissions/{sid}` now send you to the form's Submissions tab, so bookmarks and links in earlier notification emails keep working. See `docs/REDIRECTS.md`.
- **Email forward.** Forwarding a submission by email now reports its result as a message on the tab (a 303 back to it) instead of a separate 422 or 502 page.
- **Migration.** None. Rollback floor: unchanged.

## v1.1.0: Form settings tab

- **Keep submissions.** The Settings tab's "Keep submissions in the admin" switch writes `store_off` (absent means keep). Off stores no answers: they are only emailed and sent to hooks. The old `store_submissions` key is no longer read, so every existing form and every form created through the API keeps storing, as before; a form whose owner had switched it off on an earlier release keeps storing until the owner saves it from the Settings tab. If email is not configured or the form has no recipient, the answers are kept anyway and a warning is logged. A send that fails later is still lost.
- **Nothing about the visitor.** With keeping off, the row holds only its id, status and time: no IP address, browser, page, referrer or attribution. The notification email still names the page and, unless "Do not record IP addresses" is on, the address. The per-form rate limit still applies.
- **Migration.** None. Rollback floor: unchanged; an older release ignores the new keys and drops them the next time it saves that form.

## v1.1.0: Theme strings

- **Declare and use.** A theme can list its words under `strings` in `theme.json` and print them with `{{t . "key"}}`; `{{t . "key" n}}` replaces `{n}` in the text. A partial called with `dict` receives them as `"Strings" .Strings`. A key the theme did not declare prints as the key. A malformed `strings` block fails `hatamoto theme check` and packing; at runtime its invalid entries are ignored.
- **Translate.** Owners edit them per locale in Theme > Strings (`<admin>/theme/strings`). A blank text falls back to the default locale's text, then to the theme's own. Saving is recorded in the audit log as `theme.strings`.
- **Default theme.** Its words (search, pager, navigation labels and more) now come from theme strings, with the same default text, so existing sites look the same until an owner changes one.
- **Not covered.** The consent banner, widget text and `hm.js` are not theme strings.
- **Migration.** None. Rollback floor: unchanged.

## v1.1.0: Form logic and new field types

- **Types.** Forms gain `heading`, `paragraph` and `divider` (layout only: nothing is submitted, stored, exported or emailed), `hidden` (value resolved by the server from a query parameter, the page, the referrer or a fixed value; the page script sends the page URL and the visitor's referrer, so without JavaScript those three store nothing) and `consent` (always required, stored as `Yes`). Fields can be half or a third wide.
- **Logic.** A field can show only when another field `is`, `is_not`, `contains`, is `filled` or is `empty`. A hidden field is never required and its value is dropped. A rule to itself, to a missing field or in a cycle is refused on save, in the admin, REST and MCP.
- **Save endpoint.** `PUT <admin>/forms/{id}/definition` saves a whole form as JSON, with the last-saved time as its version: a stale save gets 409 with the current version, an invalid definition 422 with a message per field. The legacy editor, REST and MCP stay last write wins.
- **Public form.** The Form widget shows and hides fields live and, on a form without captcha, shows errors next to each field without a page reload. Without JavaScript it posts as before.
- **Email, CSV and API.** A field with `in_email: false` is left out of the notification email; an email field with `block_free_email` refuses free-provider addresses. CSV export skips layout fields. The public form JSON also carries the new keys (`in_email`, static hidden values), which are not secret.
- **Migration.** None. Rollback floor: unchanged; an older release ignores the new keys and drops them the next time it saves that form.

## v1.1.0: idle plugin instances are closed after 5 minutes

- **Idle eviction.** A plugin's pooled instances that have not been used for 5 minutes are closed, leaving one warm instance per plugin (the most recently used one). A burst of traffic that grew the pool no longer holds that memory until restart; when traffic returns, instances start again on demand. The window is fixed.
- **Newest instance first.** The pool reuses the most recently returned plugin instance, so steady low traffic lets extra instances idle out and shrinks the pool to one.
- **Memory tab.** Settings, Performance, Memory states the policy and shows "Closed since start: N", the number of instances closed this way since the server started.
- **Migration.** None. Rollback floor: none.

## v1.0.9: encoding/json v1 is banned; JSON v2 across the backend

The backend, the admin, MCP and REST output and the plugin SDK now use the JSON v2 packages (`encoding/json/v2`). The sections below on empty lists, the plugin host and the platform encoder give the detail.

- **Empty lists.** Nil slices and maps are written as `[]` and `{}` in REST, admin and MCP output; they were `null`. Clients that tested for `null` should test for an empty list.
- **Stricter requests.** Request bodies with a repeated member name, invalid UTF-8 or data after the JSON value are rejected. A member whose name differs only in case (`Title` for `title`) is usually ignored, not rejected: the request succeeds but that field has no effect, so send each member name exactly as documented (some use camelCase, e.g. `nodeId`). A few endpoints, such as the author endpoint, reject unknown or wrong-case members with 400 instead.
- **Webhooks and plugins.** Webhook bodies and their HMACs, and the bytes between host and plugin, are unchanged byte for byte.
- **SDK.** `hatamoto.dev/sdk` 0.19.0 needs Go 1.27 to build a plugin; plugins built for earlier SDKs still load.
- **Stored JSON.** The upgrade step normalises known mixed-case keys in stored JSON. `hatamoto doctor json` (read-only) reports any stored row that would fail strict reading or still has a case-variant key; it exits 1 if a row fails and 2 if it cannot connect. A row that still fails strict reading errors loudly instead of being half read.
- **Contributors.** The build fails on a new `encoding/json` (v1) import outside `backend/migrations/`.
- **Migration.** The upgrade step `202611051000_normalise_stored_json_keys` rewrites the keys. Rollback floor: unchanged; the previous release reads what this one writes (`[]` where it wrote `null`).

## v1.0.9: CSV import and export

- **Export.** **Export CSV** on a content type's list downloads its entries as CSV with the columns you pick: fixed columns plus one `attr:<path>` column per attribute. Cells that could run as a spreadsheet formula are prefixed with `'`.
- **Import.** **Settings, Import, Import a CSV file instead** loads a CSV file into one content type in three steps: upload, map the columns, dry run and import. The Key column makes a second import update instead of add; an export writes `id:<id>` as the key of entries that were not imported, so any exported file imports again as updates. New entries are drafts unless the file gives a status. Updating by key changes only what the file carries: an empty cell or an unmapped column keeps the stored value, the default status applies to new rows only, and a JSON cell replaces its object. Clearing a value is not possible through CSV; edit the entry in the admin.
- **Dry run.** `entity.Service.Import` takes `DryRun`: the whole path runs in a transaction that is rolled back, with no event, cache purge or stored row.
- **Limits.** 32 MiB, 50 000 rows, 500 rows per batch. `order` is not imported. The `entity.before_save` hook runs in a dry run.
- **Migration.** None. Rollback floor: none (imported rows carry `metadata.import_key` as for any import).

## v1.1.0: Email protection

- **Encoded addresses.** Email addresses and `mailto:` links on public pages are now written as character references, so simple harvesters that read the visible page miss them while visitors still see and click them, with scripts off too. It is on by default, existing sites included. Code, scripts, comments, the head, feeds, plugin routes, `llms.txt`, the API and the editor preview keep the plain address. The organisation email in structured data (Organization or LocalBusiness) also stays readable in the page source; leave that field empty if you do not want it published. Turn it off under Settings > Privacy > Protect email addresses.

## v1.1.0: Public link prefetch

- **Prefetch on hover.** Public pages carry one `speculationrules` block that prefetches same-site page links when a visitor hovers them, so the next page opens faster. Prefetch only, never prerender. It skips the admin address, non-page routes, logout-like paths, links with a query string and file downloads.
- **Theme switch.** A theme turns it off with `"prefetch": false` in `theme.json`. There is no admin setting. Preview, canvas and access-notice pages carry no block.
- **CSP.** The strict script policy now reads `script-src 'self' 'inline-speculation-rules'`; the keyword permits speculation rules only, never an executable inline script. The default policy is unchanged.
- **Privacy.** A custom admin address is never printed on public pages; only the legacy `/admin` is named.
- **Migration.** None. Rollback floor: unchanged.

## v1.1.0: Expiring user access

- **End date.** Invites and users take an optional **Access ends on** date (end of that day in the site time zone). Once it passes, sign-in is refused, live sessions are refused on the next request and the API keys the person created stop working. Extending or clearing the date restores sign-in, not old sessions or keys.
- **Worker.** A new hourly job `user_access` revokes sessions and keys, writes a `user.access_ended` audit entry and mails the other owners three days before an end. It can be switched off with `WORKER_DISABLE_JOBS=user_access`; the request-time check does not depend on it.
- **API.** The JSON users endpoints accept `access_ends_at`, owners only.
- **Migration.** Two additive columns (`access_ends_at` on users and on user tokens, plus two bookkeeping columns on users). Rollback floor: unchanged; an older release ignores the columns, so users with an end date can sign in again.

## v1.0.9: Popular content

- **Template func.** `popular "post" 5 30` lists the published entities of a schema with the most pageviews over the last 7, 30 or 90 days (any other value or none means 30; limit 1 to 50), the newest filling any gap so the list is always full.
- **Loop order.** The Loop widget's Order accepts `popular_7`, `popular_30` and `popular_90` (Most viewed). It lists the same entities as the func and works with the term, author and attribute filters and with paging (the first 100 rows are served).
- **Data.** Views are the pageview beacons in the daily traffic rollup, summed per entity over UTC days including today. Visitors without script and bots are not counted; only the 100 busiest pages of each day are kept, so a small page on a busy site can have no views. A trailing slash, a locale prefix and upper case count for the same entity; a slug with capitals or non-ASCII letters is never ranked. The list refreshes about once a minute, and no view count is shown on pages or in structured data.
- **Failures.** If the rollup cannot be read the list falls back to the newest entities and the page is served but not cached.
- **Migration.** None. Rollback floor: remove popular loop orders first, an older release refuses them.

## v1.3.0: SDK 0.20.0, entity terms for plugins

- **Terms on entities.** For a plugin whose `sdk` range requires 0.20 and that holds `terms.read`, `entities.get` and each item of `entities.list` carry `terms`: `[{kind, slug, name}]`, ordered by kind, then name (`[]` when the entity has none). Plugins built for `^0.19` or older, and plugins without `terms.read`, get the same bytes as before.
- **Term filter.** `entities.list` takes `term: {kind, slug}` and keeps only entities carrying exactly that term (child terms do not match). It needs `terms.read`; an unknown term gives an empty page. In a run's fetch phase it applies to public entities only.
- **SDK.** `hatamoto.dev/sdk` 0.20.0 adds `EntityTerm` and `EntityTermFilter`; `CompatibleWith` now ends at `0.19.0`. `EntityEvent` is unchanged.
- **Migration.** None. Rollback floor: unchanged; a plugin that declares `^0.20` loads only on a server that serves SDK 0.20.

## v1.0.9: PDF widget

- **Widget.** A new **PDF** widget (Media group) shows a PDF from the media library in the browser's viewer, with a download link (the editor preview and sites with a live community script show the link only, as those pages cannot frame a file) and, when the library knows it, the file size. On a phone only the link shows. Height is 200 to 2000 pixels. No script runs on the page.
- **Same-site framing.** A PDF served from `/media/` now allows framing by your own pages (not by a page in a CSP sandbox) (`X-Frame-Options: SAMEORIGIN`, `frame-ancestors 'self'`); other sites still cannot frame it, and every other file keeps `DENY`.
- **Page policy.** The public page's `frame-src` adds `'self'` next to `https:`, so the frame also works on a site served over plain http. `object-src` stays `'none'`.
- **Picker.** The media picker takes a `type` parameter (`document` lists PDFs only; the default stays images), and a widget property can ask for it with `x-hm-accept`.
- **Migration.** None. Rollback floor: unchanged; an older release does not know the `pdf` kind and would refuse a page that uses it, so remove the widget before you roll back.

## v1.0.9: Plugin host and SDK 0.19.0 on JSON v2

The plugin host and the Go SDK read and write plugin data with the JSON v2 packages. Bytes between host and plugin are unchanged: plugins built for earlier SDKs (`^0.5` to `^0.18`) load and run as before.

- **SDK needs Go 1.27.** `hatamoto.dev/sdk` 0.19.0 declares `go 1.27`; build plugins with Go 1.27 or newer.
- **Source compatible types.** `json.RawMessage` is an alias of `jsontext.Value` in Go 1.27, so SDK types that now use `jsontext.Value` need no change in plugin code.
- **Same bytes for your types.** The guest and the host marshal SDK types and the types you write (call arguments, results, run summaries) with the v1 behaviours pinned: `omitempty`, `time.Duration` as nanoseconds, byte arrays as number arrays, `MarshalJSON` and `MarshalText` methods, and repeated member names inside raw JSON. Your tags need no change. The guest reads your types back the same way (nanosecond durations, byte arrays, `,string`, names folded by case only, merging into a filled value); the host decodes only SDK types. The one difference left: a struct with two fields that share a JSON name now fails to marshal instead of dropping both.
- **Changeset payloads.** A changeset payload that cannot be encoded now returns `invalid_argument` instead of staging `{}`.
- **Lenient manifests.** A repeated member in a `plugin.json` list element loads, the last one wins.
- **Stricter settings validation.** Plugin settings validation rejects invalid UTF-8 that v1 replaced.
- **One manifest decoder.** Plugin manifest reads in the admin packages screen, the updater, the settings CLI and at boot use the same decoder as install.
- **Migration.** None. Rollback floor: unchanged.

## v1.0.9: Admin branding

Settings > Branding: admin name, logo, accent colour and a Managed by line for the sign-in page and admin; colours that fail contrast are refused.

- **Where it shows.** The sign-in page and the admin sidebar and footer. The public site, its logo and theme, and the emails are unchanged.
- **Contrast.** The accent must reach 4.5:1 on both the white admin background and the tinted highlight. The dark theme gets a lighter shade of it, worked out so every pair still passes. Reset to default clears all of it.
- **Migration.** Five expand-only text columns on site config. Rollback floor: unchanged; an older binary ignores them and shows the default look.

## v1.0.9: Additional CSS

- **Setting.** Theme > Additional CSS (owners only) takes the site's own CSS, up to 64 KB. It is checked on save (`@import`, `expression()`, `javascript:` URLs, `behavior` and `-moz-binding` are refused, with the line named) and served as its own fingerprinted stylesheet, linked after the theme's.
- **WordPress import.** The old site's custom CSS comes across into the setting; refused parts are kept as a comment and listed in the report.
- **Migration.** None: the CSS is stored in the existing site config. No new dependency.

## v1.0.9: Jobs screen

Settings > Jobs (owners only) lists every scheduled job, core and plugin, with its schedule, last run, duration, result, last error and next run, and has a Run now button for the safe core jobs (never for jobs that send data out or for plugin jobs).

- **Stored last run.** Each job's last run is kept in the database, so a replica without the worker shows it too. No history, one row per job.
- **Job ids.** The fixed jobs now log under the same names `WORKER_DISABLE_JOBS` uses (`retention_purge`, `agent_verify` and so on, not the hyphenated forms).
- **Migration.** One new table `hatamoto_job_status` (expand-only). No new dependency. Rollback floor: an older release ignores the table.

## v1.0.9: Version history limit

- **Setting.** Settings > Versions (owners only) sets how many earlier versions of each item are kept, 10 to 500. The daily prune reads it on every run.
- **Default raised from 20 to 50.** More history is kept; nothing extra is deleted on upgrade.
- **Live versions are kept.** A version that was live in the last 30 days is never pruned and does not count against the limit. The versions panel states the rule and marks those versions Live.
- **Migration.** Two expand-only changes (a `live_at` column on versions, one column on site config). Rollback floor: unchanged; an older binary ignores both and prunes to 20 again.

## v1.0.9: Custom and self-hosted fonts

Owners can upload `.woff2` fonts or download a Google font once, then pick body and heading fonts under Theme > Colours and fonts. Public pages serve the fonts from the site with `font-display: swap` and preload the body font. Visitors never contact Google.

- **Limits.** 2 MB per file, 20 uploads, 60 font files in total.
- **Export and backup.** Fonts are stored in the database and travel with export, import and backup.
- **Reserved address.** `/fonts/...` is now served by the site, like `/preview` and `/theme`: `/fonts` can no longer be the admin address, and an entry or schema URL under `/fonts/` stops resolving. Move such content to another path before you upgrade. Only `/fonts/<64 hex>.woff2` skips the site-access gate; any other `/fonts/...` page follows the mode.
- **Migration.** One new table (expand-only). No new dependency, so docs/DEPENDENCIES.md is unchanged. Rollback floor: an older release ignores the table and the chosen family falls back to the system stack.

## v1.0.9: Manual order and page tree

Pages, posts and terms can be put in a chosen order. Entities get a **Reorder** page (Move up, Move down, Indent, Outdent as plain forms); terms get the same buttons in Settings > Taxonomies. Agents use `entities_reorder` and `terms_reorder`, and `PATCH /entities/{id}` accepts `position`. Themes opt in with `order: "manual"` in a loop or `query`, and `terms "kind" 10 "manual"`.

- **Behaviour.** Reordering saves no version and keeps `updated_at`; a plugin's page stays the plugin's. Moving to another parent redirects the old address.
- **Migration.** Two additive columns (`sort_order`, default 0). Rollback floor: unchanged. An older binary ignores them.

## v1.0.9: ads.txt and app-ads.txt

Settings > SEO has a new ads.txt tab (owners only). Write your `ads.txt` and `app-ads.txt` there and the site serves them at `/ads.txt` and `/app-ads.txt` as plain text. Every line is checked on save and a bad one is named ("Line 2: ..."). An empty file answers a plain 404, unless a Settings > Redirects rule has `/ads.txt` as its source: then the redirect applies. A saved file takes precedence over such a rule. The AdSense card in Settings > Tracking links to the tab and adds the AdSense line for the saved id.

- **Caching.** Served with `Cache-Control: public, max-age=60, s-maxage=60`.
- **Site access.** Like the sitemap, both files answer a plain 404 (503 with `Retry-After` in maintenance mode) while coming soon, maintenance or password mode is on, never the themed page.
- **Migration.** None. Rollback floor: unchanged. An older binary ignores the two new settings keys and `/ads.txt` returns the themed 404; an SEO save on the older binary drops them.

## v1.0.9: Schedule an unpublish, share a draft

- **Unpublish at.** Pages, posts and other entries can be set to go back to draft at a chosen time, with an optional redirect from the old address. Publishing again turns the redirect off.
- **Share preview.** Make a private link to a draft that works for 1 hour to 30 days and can be revoked. A link stops working once the entry is published, archived or deleted. Search engines are told not to list it.
- **Migration.** Two new tables (expand-only). The previous release ignores them: scheduled unpublishes and preview links stop working until you upgrade again.

## v1.0.9: Media library plus

The media library now accepts SVG, can replace a file in place, and groups files in folders.

- **Safe SVG.** SVG uploads are cleaned by an allowlist before they are stored (scripts, event handlers, `foreignObject`, external links and DOCTYPE are removed or refused). The upload says what was removed and refusals give a reason and line. SVGs are served with a locked-down policy and shown only through an image tag. This applies to the admin, REST, MCP, plugins, changesets and site import.
- **Replace file.** Replaces the bytes at the same id, file name and address, rebuilds the resized copies, refreshes the page cache and writes an audit row. Same kind and extension only; quota counts the size difference.
- **Folders.** One level, 1 to 60 letters, digits, spaces, hyphens or underscores. Library filter, bulk move, picker filter, `folder` on the REST media list and plugin host, and `folder` on MCP `media_upload`. Only new folder names are checked: a folder value already stored, for example a nested path set earlier through the REST API or a plugin, stays listed, filterable and movable, and the REST and plugin `folder` filter still accepts it.
- **Cache header change.** Media files are now served with `Cache-Control: public, max-age=86400, must-revalidate` and an ETag, so a replaced file shows within a day.
- **No migration.** No new dependency, so docs/DEPENDENCIES.md is unchanged.

**Rollback floor: unchanged.** An older release ignores folders it does not know and serves a stored SVG as a download instead of showing it, because it sniffs content differently.

## v1.0.9: Backup retention

Settings > Backups has a new "Backups to keep" page, opened from the ⋯ menu next to "Back up now". Owners choose how many finished backups of each kind (manual, pre-update, scheduled) stay on disk, from 1 to 50. Lowering a count asks for confirmation first and says how many backups it deletes.

- **Higher defaults.** Without any setting the server now keeps 10 manual, 5 pre-update and 7 scheduled backups (it kept 5, 2 and 3). Backups take more disk space: check your free space before upgrading.
- **Environment variables still win.** `HATAMOTO_BACKUP_KEEP`, `HATAMOTO_BACKUP_KEEP_PRE_UPDATE` and `HATAMOTO_BACKUP_KEEP_SCHEDULED` override the form, and the page shows which one fixes a count. A value above 50 is treated as 50 and logged as a warning; zero, a negative number or text is ignored and logged.
- **Upgrade warning: values above 50.** An environment value above 50 is now treated as 50. If you have more than 50 backups of a kind, the first backup after updating (of any kind, including a scheduled one) deletes all but the newest 50 of that kind. Copy the older ones elsewhere first, or lower the value yourself before you update.
- **Where it is stored.** The counts live in `backups/retention.json` in the data directory. It is not part of a backup archive and a restore leaves it alone.

**Rollback note.** An older release ignores `retention.json` and keeps only 5 manual, 2 pre-update and 3 scheduled backups (or what its environment variables say). Its next backup removes the older ones, so a higher count you set here is lost on downgrade. Copy backups you want to keep elsewhere first.

## v1.0.9: JSON responses use [] and {} for empty lists and maps

REST, admin and MCP responses now say `[]` or `{}` where they used to say `null` for an empty list or map, and request bodies are read more strictly.

- **Empty lists and maps.** A list or map with nothing in it is now `[]` or `{}`. Zero numbers, false flags and empty values that were left out are still left out.
- **Stricter requests.** A request body with a repeated key, data after the JSON value or invalid UTF-8 gets 400, and field names must match their case exactly.
- **Plugin bridge limit.** A plugin bridge body over the size limit now gets 413.
- **MCP text.** `<`, `>` and `&` are no longer escaped in MCP tool output text.
- **Command-line JSON.** `hatamoto ... --json` output prints `[]` and `{}` for empty lists and maps, where it printed `null`, and no longer escapes `<`, `>` and `&`. A script that tests for `null` needs updating.
- **Command-line attributes.** `hatamoto entity create --attrs` rejects a JSON object with a repeated key or invalid UTF-8.
- **JSON-LD checks.** The JSON-LD check (`ValidateJSONLD`, and JSON-LD sent through MCP) rejects a repeated key and data after the JSON value, and reports the block as invalid JSON.
- **Plugin bridge.** The admin plugin bridge rejects a repeated key, a field name in the wrong case, and data after the JSON value with 400.
- **Migration.** None.

**Rollback floor: unchanged.** The previous release reads `[]` and `{}` the same way.

## v1.0.9: Content packages use the new JSON reader

Content, taxonomy, changeset and settings data, the page builder, imports and JSON-LD now use the same stricter JSON reading and writing as the API.

- **Empty lists and maps.** Empty lists and maps in entity, taxonomy, changeset and settings output, and in the rows saved from now on, are `[]` and `{}` instead of `null`. The previous release reads them fine.
- **Stricter files and requests.** Builder documents now reject only a repeated key and data after the JSON value (a field name in the wrong case still loads). The archive import manifest and header now reject only data after the JSON value. Menu and tag declarations reject a repeated key, an unknown key and data after the JSON value (key case is still ignored). Locale-conversion plans, taxonomy admin request bodies, the analytics tracking beacon (400 on trailing data), reusable schemas (repeated keys) and the WordPress SEO settings upload are checked more strictly as well.
- **Repeated keys and invalid UTF-8 in stored content.** A widget schema's `object` defaults and a section template's content that repeat a key or contain invalid UTF-8 are now rejected. A `theme.json` with invalid UTF-8 now fails to load.
- **JSON-LD.** Custom and plugin JSON-LD with a repeated name or invalid UTF-8 is dropped. If a plugin's site graph has invalid UTF-8, the page falls back to the core graph. JSON-LD still escapes `<` and U+2028.
- **Stored values.** No stored hash or fingerprint changes.
- **Migration.** None.

**Rollback floor: unchanged.** The previous release reads the new rows the same way.

## v1.0.9: Platform JSON on the new encoder

Webhooks, packages, releases, backups, the updater, the supervisor, two-factor, forms, plugin runs and imports now use the same JSON reader and writer as the API. Everything that is signed, verified or sent to a receiver keeps its exact bytes.

- **Agents analytics.** The admin responses for series, top, never fetched, top paths and by status say `[]` or `{}` where they said `null` for an empty list or map.
- **Author create and update.** The body is read strictly. An unknown field, a field name in the wrong case, a repeated key or data after the JSON value gets 400 with `invalid JSON body`.
- **Robots policy.** The PUT body is read strictly in the same way, and a body over the size limit gets 413 where it got 400.
- **Forms.** Form fields, settings, submission data and metadata are stored as `[]` or `{}` instead of `null`. The previous release reads them fine.
- **Backups and supervisor.** The backup manifest and its sidecar file, and the supervisor `state.json`, write `[]` and `{}` for empty lists and maps. The previous release reads them fine.
- **Imports.** The stored import options leave out the types list when it means all types. An empty list still means none.
- **Plugin runs.** A run progress or summary document with invalid UTF-8 is refused. A repeated key is still accepted.
- **Package registries.** Signing a registry index now also covers a raw `&`, `<` or `>` correctly. Signed indexes made earlier still verify and published registries do not change.
- **Package errors.** The error wording of package manifest and index parsing changed.
- **Registry meta files and release keys.** `hatamoto registry build` now reads its meta file case-sensitively: a key in the wrong case (`Title` for `title`) is an unknown member, and a repeated key or invalid UTF-8 is refused. Release key files are refused the same way for a repeated member or invalid UTF-8. Fix the file and build again.
- **Plugin manifests.** A plugin package whose `plugin.json` repeats a member name (also by case), or spells a field with a different `_` or `-` (`allowedHosts` for `allowed_hosts`, `request-headers`), is refused when a package is uploaded, installed from a URL or registry, or added to a registry index, so the permissions shown and approved are the ones enforced. Plugins already installed keep loading, even with such a manifest (a name repeated by case only reads as the last one, as before). Theme and signature manifests are still read tolerantly.
- **Uploaded backups.** A backup manifest with invalid UTF-8 in an uploaded archive is now refused.
- **Agents endpoints.** The agents, errors and hits endpoints may return `[]` where they returned `null` for an empty list.
- **Unchanged byte for byte.** Webhook bodies and their HMACs, release records, signed indexes and channel manifests, and passkey data.
- **Migration.** None.

**Rollback floor: unchanged.** The previous release reads the stored `[]` and `{}` values the same way.

## v1.0.9: Contact button

A new **Contact button** widget in the page builder, and a floating contact button for the whole site (Settings > Contact button, off by default). Both are plain links that open WhatsApp, a phone call, a text message or an email. A blank number or address uses the phone or email from the business details of the page's language. No script runs and nothing is sent to a third party until a visitor taps the link.

- **Floating button.** One fixed link on every public page except the preview, 404, error and site access pages. It respects the phone's safe areas and is hidden in print. A theme with its own base layout calls the `contact-float` partial to show it.
- **No migration, no new dependency.** The settings live with the other theme settings.

**Rollback floor: unchanged.** The previous release ignores the saved setting and shows no floating button; a page that holds a Contact button widget keeps its other content but the widget is not published until you upgrade again.

## v1.0.9: Off-site backups

Settings > Backups has a new Off-site copy card. Point it at an S3-compatible bucket (Amazon S3, Cloudflare R2, Backblaze B2, MinIO or similar), pick a daily or weekly time in UTC, and each scheduled backup is uploaded (the provider checks each part's SHA-256 on receipt, and the size and recorded checksum are read back) and pruned to the number of copies you keep. "Back up and upload now" runs one on demand. The backups table gains an Off-site column and the dashboard health card an Off-site backup row.

- **Scheduled backups.** The schedule takes a new backup kind, `scheduled`, kept on disk per `HATAMOTO_BACKUP_KEEP_SCHEDULED` (default 7). Uploads run inside the backup lock, so they never overlap another backup or an update's backup.
- **Restore from the bucket.** `hatamoto backup list --remote` and `hatamoto backup restore --from-offsite <id>` work on a machine with no database; the target comes from `HATAMOTO_OFFSITE_*` (the secret key from the environment only).
- **No new dependency.** The S3 client is part of the binary (see docs/DEPENDENCIES.md).
- **Keep it private.** A backup holds the database and `secrets.env`: use a private bucket with server-side encryption.
- **Migration.** One new table (expand-only).

**Rollback floor: unchanged.** The previous release runs against the migrated data and ignores the new table; scheduled backups and uploads stop until you upgrade again.

## v1.0.8: Site access

- **Site access: coming soon, maintenance and password modes.** Settings > Site access holds the public site back with a themed page, a 503 with `Retry-After`, or one shared password, while signed-in admin users still see the real site. A banner reminds owners and editors on every admin page. New columns only (expand-only); the previous binary ignores them and shows the site as open.

## v1.0.8: Tag packs

A plugin package can now add tracking tags to Settings > Tracking with JSON files only (`tags/<name>.json`): no code, no permissions. Each tag loads after consent, adds only its own hosts to the page policy while it is on, and shows as "Tag pack" on the page. Registries list the hosts and category before install.

**Rollback floor: unchanged.** Servers older than this release refuse a package with `tags/`. Uninstall tag packs before downgrading: a saved pack tag makes every Settings > Tracking save fail on an older server.

## v1.0.8: Tag manager in Settings > Tracking

Settings > Tracking loads 13 common tags (Google Analytics 4, Tag Manager, Ads, Meta, Clarity, UET, LinkedIn, TikTok, Pinterest, Tawk.to, Crisp, HubSpot, AdSense) from one fingerprinted script, after cookie consent, with the page policy widened only for the tags you turn on.

- **Off by default.** With no tag on, public HTML and the policy header are byte-identical to before.
- **Signed-in users.** A shared switch (on by default) skips tags when the new `hm_member` cookie is present. Previews and the editor never load tags.
- **Conversions.** One `hm:conversion` event per form success carries the submission id.
- **Plugins moved into core.** The first-party `gtm` and `google-analytics` plugins are folded into this page on upgrade and removed; a one-time notice and audit entries record it. The tag is turned on only if the plugin was really running; an ID that is not valid for the tag leaves the plugin installed.
- **Migration.** One new table (expand-only).

**Rollback floor: unchanged.** The previous release ignores the new table; the removed plugins would have to be installed again and their IDs entered again, because their settings are deleted with them.

## v1.0.8: Cookie consent banner and Consent Mode v2

Settings > Privacy adds an optional cookie banner. Visitors can accept all, reject all or choose Analytics, Marketing and Functional, and the choice is announced to your scripts through `window.hm.consent`, the `hm:consent` event and Google Consent Mode v2. A choice is remembered for 12 months; the page shows daily counts of the choices without storing any visitor data.

- **Off by default.** Until you turn it on, public pages are byte-identical to before.
- **EU and UK mode.** Shows the banner by the country header of your CDN (`CF-IPCountry` or `CloudFront-Viewer-Country`); the page HTML and its cache are the same for every country.
- **Public API.** `GET /api/v1/public/consent/region` (never cached) and `POST /api/v1/public/consent` (daily counter, limited per IP).
- **Migration.** Two new tables (expand-only). No SDK, hook or plugin manifest change.

**Rollback floor: unchanged.** The previous release runs against the migrated data and ignores the new tables.

## v1.0.8: Plugin SDK 0.18.0 adds eight things first-party plugins need

SDK 0.18.0 is an additive minor over 0.17: plugins built for earlier ranges keep loading. The first publish takes the public SDK repository from v0.13.0 to v0.18.0 in one commit.

- **Request headers.** `request_headers` in `plugin.json` lists extra request headers (a webhook signature, say) passed to the plugin's routes. `Authorization`, `Cookie`, hop-by-hop headers and any header that carries the visitor's address (`X-Forwarded-For`, `True-Client-IP`, `CF-Connecting-IP`, `Fastly-Client-IP` and the like, refused by name and by shape) are never passed. An update that adds a request header asks for confirmation. The plugin page lists them.
- **Cookies on public routes.** The cookies a plugin declares in `cookies` reach its public routes (`HTTPRequest.Cookies`) and the route may set them (`HTTPResponse.SetCookies`) under `hmp_<plugin>_<name>`, with the limits and flags `render.page` already uses. Responses that set a cookie are never cached, and a public route of a plugin that declares cookies is never shared-cacheable (`Cache-Control: private`, `Vary: Cookie`). Plugins built for older ranges that already declare `cookies` now receive them on public routes too.
- **Page security hosts (`csp`).** `plugin.json` can list https hosts for `script_src`, `connect_src`, `frame_src` and `img_src`. The permission prompt and the plugin page show them, and an update that adds one asks for confirmation. A community plugin may only list image hosts. Wildcard hosts are refused in `script_src`, and everywhere over a shared suffix (`*.github.io`) or an IP address. The hosts join the public pages' policy while the plugin is enabled (`script_src` and `connect_src` take effect; images and frames are already open to https).
- **Translations from a run.** `changeset.entity.upsert` takes `translation_of` (an entity id or the source key of an earlier entity). Publishing joins the staged entity to the source's translation group; reverting undoes the link.
- **Caption and credit on media.** `changeset.media.attach` takes `caption` and `credit`; publishing stores both on the media record (new nullable `credit` column). The owner edits the credit on the media page, and `media.get`/`media.list` return caption and credit.
- **Reviewed alt text changes.** `changeset.media.alt { media_id, alt }` stages a new alt text for a media item the owner uploaded; the run declares `proposes: ["media_alt"]`. Every change is listed in the review as old text and new text, and the owner decides on each. Publishing applies it, reverting restores the old text. Nothing else on the media row changes.
- **Content reads in the fetch phase.** `entities.get`, `entities.list`, `entities.translations`, `media.get` and `media.list` now work while a run fetches, and return only what an anonymous visitor can see: drafts, scheduled and archived entities, variants, hidden people, locales the site does not serve and media no public page uses are never returned. A fetch step may make 200 such reads. Terms, menus, redirects and forms stay transform only, and `http.fetch` is unchanged.
- **Content types from a plugin.** A plugin package can ship `schemas/<name>.json` without a section template. The type is created when the plugin is enabled (the prompt says "Create the content types ..."), is never overwritten, and stays when the plugin is disabled or uninstalled. Uninstall has an off-by-default option, "Also remove content types and their content", that removes only the types the plugin installed. It needs a recent sign-in and the plugin name typed back, and deletes each entry like a normal delete, so webhooks and other subscribers hear about it. New nullable `origin_plugin` column (expand-only).

**Rollback floor: unchanged.** The previous release ignores the new `credit` and `origin_plugin` columns. Content types a plugin installed stay as ordinary types after a rollback, and a translation link made by a changeset stays.

A plugin that uses `csp`, `request_headers`, `translation_of`, `media_alt` or content types must declare `"sdk": "^0.18"`: an older host ignores those fields without an error.

## v1.0.8: WebP and AVIF image copies

- Resized images are also served as WebP (AVIF where it is smaller), with the original format as fallback. Settings > Media can rebuild the copies of existing images, and copies of WebP uploads are now real WebP files. Source builds need `-tags nodynamic`. Additive; no breaking change.

## v1.0.8: Plugins change content through runs and changesets (breaking for plugins that write)

Core 1.1.0 with SDK 0.17.0 is a deliberate hard break of the plugin write API. A plugin can no longer change live content directly: it starts a run, stages its writes into a changeset, and the owner publishes or discards the changeset. There is no compatibility shim. Read the upgrade note before you move: [Plugins write through runs](UPGRADES.md#plugins-write-through-runs).

- **Removed permissions.** `entities.write`, `terms.write`, `menus.write`, `media.write` and `redirects.write` no longer exist. A plugin that requests one is not loaded: it stays installed, shows the reason on the plugins page, and its imports, webhooks and cron jobs stop until you install a version built for runs. Grants you stored for them are ignored.
- **Removed host functions.** `entities.create`, `entities.update`, `entities.set_status`, `entities.delete`, `terms.save`, `terms.delete`, `menus.save`, `menus.add_item`, `menus.delete_item`, `media.upload`, `redirects.create` and `redirects.delete`. A call answers `unavailable` and names the replacement.
- **Plugins that never wrote content** (built for `^0.5` to `^0.16`) load and run as before.
- **Argument limits on the new functions.** The run and changeset functions refuse arguments nested deeper than 32 levels, arrays over 10,000 elements and requests over 200,000 JSON tokens with `invalid_argument`. Functions that existed before keep their limits; see the plugin API reference.
- **The update check does not warn.** The pre-update check compares SDK ranges only, so a plugin built for `^0.16` that requests a removed permission passes it. Check your plugins before you update.
- **Migration.** New tables and columns only (expand-only).

**Rollback floor: unchanged.** The 1.0.x binary runs against the migrated data and ignores the new tables. Publish or discard every open changeset before you roll back: 1.0.x cannot show or publish one, so its staged content would only wait for the 72 hour expiry. A plugin built for runs does not load on 1.0.x.

## v1.0.8: Business details live per locale

Every locale, the default one included, now has its own business details, edited under Settings > Locales > Business details. The default locale's card comes first and is your organisation and the fallback for the others. Settings > General keeps Identity, Homepage and Email, and the notification email moved into its Email card.

- **Upgrade.** A migration folds the card stored for the default locale into the default business, and copies the values it overrode into the other cards so those locales print what they printed before. A site whose default locale card differed from the site-wide details may see its Organization change once. Read the upgrade note before you move: [Business details live per locale](UPGRADES.md#business-details-live-per-locale).
- **Office switch.** The default card has **This locale has an office**. The upgrade turns it on where the old default card had an office, so a default page that printed a local business keeps it.
- **Not inherited.** A field that the old default card set but the site-wide details left empty is marked "Not inherited, empty" on the other cards, with a switch to inherit again.
- **Default locale change.** Changing the Language in Settings > General folds the new default locale's card into the default business and keeps the old default's own details (address, office, name and the rest) as its card.
- **REST (client-visible change).** `business_profile` is the default locale's business, so besides today's keys it now carries `office` and the locale-only fields (`name`, `country_name`, `image`, `business_type`, and the address extras). `locale_profiles` holds the other locales only, and a card may carry `no_inherit`. Clients must tolerate these new keys. A write of a non-null card under the default locale's tag in `locale_profiles`, which used to succeed, now answers 422: write it to `business_profile` instead. A `null` still deletes a stored leftover.
- No SDK, hook or plugin manifest change.

**Rollback floor: unchanged.** The previous release runs against the migrated data; see the upgrade note for what it shows.

## v1.0.8: SEO settings over the API and MCP

An owner, or a script with an API key, can now read and change the site's SEO settings through `GET` and `PATCH /api/v1/settings/seo`, and an MCP client can do the same with five new tools. This is a minor, additive release.

- **Scopes.** Two new API key scopes, `read:seo` and `write:seo` (`write:seo` implies `read:seo`). Existing keys do not gain them, except `*` keys, which allow everything and so can now read and change SEO settings too (site-wide noindex, robots lines, the AI-crawler policy). Review any `*` key before you upgrade. The admin key form lists them as **Read SEO settings** and **Change SEO settings**.
- **REST.** `GET` needs `read:seo`, `PATCH` needs `write:seo`; an owner session works too. `PATCH` merges: absent fields are unchanged, `null` deletes a map entry, unknown keys are refused, and invalid input answers `422` with a `fields` map. The IndexNow key is never returned and cannot be set. Fields keep their stored polarity (for example `monitor404.disabled`). This is the only non-entity route an API key reaches besides the existing allowlist.
- **MCP.** `seo_get`, `seo_update` (`write:seo`), `seo_preview`, `seo_analyze` and `seo_404_list`; all but `seo_update` need `read:seo`.
- Every change writes an audit row with the way in, the key and the sections changed.
- No SDK, hook or plugin manifest change.

**Rollback floor: unchanged.**

## v1.0.7: Shared content in template lists on multi-locale sites

Theme data funcs (`recent`, `query`, `terms`, `attrValues`) now include shared (`und`) content plus the default locale on multi-locale sites. Known limit: on a non-default locale page the lists still use the default locale plus shared content.

- Single-locale sites are unchanged.
- No SDK, hook or plugin manifest change.

**Rollback floor: unchanged.**

## v1.0.7: Business details over the API and more graph fields

An owner, or a script with an owner token, can now read and write the business profile and the per-locale cards through `GET` and `PATCH /api/v1/settings/site`. The profile also gains the fields the Organization and LocalBusiness graph could not print before, all editable in Settings > General > Business details and on each locale card.

- **REST.** `GET` returns `business_profile` and `locale_profiles`. `PATCH` leaves absent fields unchanged, replaces the profile whole, replaces or deletes (`null` or `{}`) a card per tag, refuses unknown keys and answers 422 with field paths when a profile does not validate. A card tag must be in the locale list on a multi-locale site. The `phone`, `business_hours` and `address` settings always replace the profile's phone, hours note and address, even when empty. Owners only.
- **Graph.** A catalogue name for `hasOfferCatalog`, a `priceSpecification` per service (price from, price to, unit), an opt-in `provider` on every catalogue service, and an `additionalProperty` list on the Organization.
- **Service addresses.** A service address may be a site path such as `/services/seo`. On a locale page it opens under that locale, elsewhere under the default locale. Full addresses are unchanged.
- **Cards.** Every new field is also editable on a locale card. An empty card value inherits the site-wide one; a provider of Not stated inherits.
- **Final JSON field names.** `business_profile`, `locale_profiles`, `catalog_name`, `service_provider` (true/false, card can override), `services[].price_min`, `services[].price_max`, `services[].unit_text`, `additional_properties[].name`, `.value`, `.min_value`, `.max_value`, `.unit_text`.
- Sites that leave the new fields empty see no change in their graph.
- No SDK, hook or plugin manifest change.

**Rollback floor: unchanged.**

## v1.0.7: Menus are always real data

Navigation now comes only from menus. Before, a site without a Header menu still showed an automatic list of its first pages and a Blog link; that render-time fallback is gone, so a location with no menu, or an assigned menu with no items, renders nothing.

- **Existing sites keep their header.** A site that relied on the fallback gets a real **Header** menu on first start after the upgrade (its first 50 published pages that are not hidden from the nav, plus Blog when there are posts). It runs once, so a Header you delete later stays deleted. A new site gets a Header and an empty Footer when setup content is chosen.
- **Several languages.** On a site with more than one language the one-time Header is built from the default-language pages and their links, and every language shows that menu (a notice is logged at the upgrade). Edit it under Menus, or give each language its own menu items there. A page whose link differs from what the menu would render (for example under a URL override the menu cannot reproduce) is stored as a fixed link with the old address.
- **Themes declare menu locations.** `theme.json` gains a `menus` key (not the existing `menu` presets key): up to 12 locations, each with an optional title and up to 24 default items, each a `url` or an `archive` slug. Templates read them with `menu "<location>"`. `hatamoto theme check` and `theme pack` refuse a malformed block. See [THEMES.md](THEMES.md#menu-locations-menus).
- **Seeding.** Activating a theme creates a menu for each declared location that has default items and none yet. An update seeds only locations the previous version did not declare. Seeding never overwrites or deletes a menu, a deleted menu returns only when the theme is activated again, and switching themes leaves menus alone.
- **The Menus picker** lists No location, then the core locations under Site, then the active theme's locations under its name; the list shows each menu's location as a badge, marked "not used by theme" when the theme does not declare it.
- **One menu per location in the admin.** Choosing a location for a menu in the admin takes it from the previous holder, which is left unassigned; saving a menu without changing its location never does. A WordPress import follows the same rule. Plugin `menus.save` and the REST menu endpoints do not take locations: menus sharing a location coexist as before and the site renders the oldest.
- **An assigned Header with no items loses its automatic links.** The upgrade seed leaves any site that already has a Header menu alone, so an assigned but empty Header now renders nothing. Add items under Menus.
- **New pages are no longer added to the header automatically.** The upgrade seed is a one-time snapshot; pages published later appear in the header only when you add them to the menu.
- **Plugins.** `menus.save` and the REST menu endpoints accept any well-formed location name and never take a location from another menu. There is no SDK, hook or manifest change.
- Migrations: additive `menus_seeded_at` column on `hatamoto_site_config`.

**Rollback floor: unchanged.** An older binary ignores the new column. The seeded menus stay: a site that was seeded keeps its real Header (the old automatic list returns only where no Header menu exists), and a seeded Blog link keeps working because it also stores its path. In the older admin, saving a menu at a theme-declared (non-core) location clears that location.

## v1.0.6: Conversions and lead attribution

**Analytics > Conversions** shows what turns into leads. A lead is every form submission that is not spam. Each submission now keeps the **first and last touch** of the visit it came from (channel, source, medium, campaign, landing page), so the page can show leads by channel per day, a funnel (Visits, Viewed 2+ pages, Saw a form, Started the form, Submitted), **AI: what you give vs what you get** (pages each AI company fetched against the visitors and leads its assistant sent back) and the Recent leads. **Analytics > Traffic** now fills its Leads and Conv. rate columns and the First touch | Last touch choice works (First is the default). Forms > Submissions gets a **Came from** card on each submission, and the CSV export gains six attribution columns after Referrer. MCP gets an `analytics_conversions` tool.

- **Privacy.** Still cookieless, with no visitor id, IP address or user agent stored. The browser keeps its visit inputs only in tab-scoped `sessionStorage`; they leave it only inside a form that is actually submitted to the site (a hidden `hm_attr` field), and are stored only with that submission and deleted with it. A form that stores no submissions stores no attribution. Nothing is sent to anyone else.
- Submissions made before the upgrade, without script or from a headless front end count as leads with channel **Unknown**; nothing is backfilled and a submit is never blocked by missing attribution.
- Two new funnel events (`form_seen`, `form_start`) are counted per visit and day. The engagement switch on the Traffic page turns them off with the other engagement counters.
- The Recent leads emails and the CSV export on the Conversions page show only to users who can view form submissions.
- **SDK 0.14.0**, additive: `form.submitted` (webhook and plugin hook) gains an optional `attribution` object with `first` and `last` touches. Plugins built for `^0.5` to `^0.13` still load; no manifest change.
- Migrations: ten nullable attribution columns on `hatamoto_form_submissions` and a funnel counter column pair on `hatamoto_traffic_daily`, both additive.

**Rollback floor: unchanged.** An older binary ignores the new columns and the new events.

## v1.0.6: Traffic tab

**Analytics > Traffic** shows where visits come from: Visits, Pageviews, Channels (direct, organic search, paid, email, social, referral, AI assistants), Sources, Campaigns, Landing pages, Devices, Countries and Engagement, with a compare period. Overview gets a **Visits by channel** chart. Everything is cookieless: only daily counts are stored, with no visitor id, IP address, user agent or referrer URL. A visit is the first pageview of a tab or an arrival from another site. MCP gets an `analytics_traffic` tool.

- A small core script, `hm-track.js`, is now added to public pages and sends the pageview beacon; the default theme's `hm.js` no longer does. A custom theme that forked the old `hm.js` and still contains the `/api/v1/track` beacon keeps counting pageviews as before but records no visits or channels (remove the beacon from its `hm.js` to get them). Headless front ends that post the old body keep counting pageviews.
- The track endpoint now ignores requests with an empty or bot-like user agent, and the script sends nothing in automated browsers, so pageview counts can drop slightly. Past data is not rewritten.
- Countries need an optional `HATAMOTO_GEOIP_DB` (a country `.mmdb` you supply; read at boot, restart to reload). Nothing is downloaded. See the [configuration reference](site/operate/configuration-reference.md).
- Engagement counting can be switched off by an owner in the Measurement card of the Traffic page.
- Channel AI assistants here and the Referrals tab can differ, because they count different signals.
- Migrations: a new `hatamoto_traffic_daily` table and a small `hatamoto_analytics_settings` table, both additive. A nightly job prunes source, campaign and landing rows after 13 months and compacts old days.
- No SDK, hook or plugin manifest change.

**Rollback floor: unchanged.** An older binary ignores the new tables, and the legacy `pageview` and `ai_referral` counters are written as before.

## v1.0.6: Search engines and a Google section in Analytics

"AI analytics" is now **Analytics**, with a new **Google** section next to Crawlers (same URLs, `/analytics/google` is new). Crawlers gains a Search engines group and an **AI only / AI + search** toggle on the hero chart. Google shows Googlebot crawls, the verified share, pages crawled of published, the median time from publishing to first crawl, a stacked response-class chart and a page table with All, Not crawled, Errors and Stale filters. Spoofed fetches are left out of page numbers, and dates are whole UTC days. Impressions, clicks and position appear only when a search performance source is connected; otherwise one notice says so. MCP gets `analytics_google` and `search_first_crawl_at` on a page's activity (additive).

- Search engine hits outside the published ranges are now decided by forward-confirmed reverse DNS before they are called spoofed.
- Migrations: a new `hatamoto_agent_search_first_crawl` table, and a relabel that turns spoofed hits from a CDN edge address into unverifiable (the daily counters move with them; it reads stored IPs only inside the existing retention and stores none). After the upgrade a background job attributes past crawler hits to pages and seeds the first-crawl table; nothing to run by hand. Both are idempotent.
- No SDK, hook or plugin manifest change.

**Rollback floor: unchanged.** An older binary ignores the new table; relabelled hits stay unverifiable.

## v1.0.1: Builder canvas and inspector, redrawn

The page builder's canvas and inspector are easier to read and to use. On the canvas: a toolbar beside the selected element (Parent, Duplicate, Wrap, Hide on this device, Delete, More), breadcrumbs and Fit, 100, 75 and 50 zoom above the page, a coloured band on Tablet and Phone, round **+** handles between elements (with **Choose an element…** and **Insert a ready-made section…**), **Enter** to edit a selected text and **Esc** to cancel, `Ctrl+K` for the command palette from the page, a shorter format bar on headings, a link panel that lists your pages and anchors, and `Ctrl+Z` to undo the last format while typing. In the inspector: a header with an **Element options** menu, a **Class** row (the word "preset" is gone from the screen), a Style tab that opens with the State switch and a few Essentials per element, source labels with one **Reset** per control, **Show on** switches for Desktop, Tablet and Phone, padding nested in margin, colours with site names, **None** and recent colours, a reordered Content tab, **Number of columns**, an **Items** panel for Tabs, Accordion and Gallery, and **Restore from an earlier version…** for a single element (new read-only route `GET /entities/{id}/builder/node-versions`).

No migration; the stored document and its keys are unchanged, and nothing new is stored. **Rollback floor: none.**

## v1.0.1: Public fingerprint scrub and opaque-origin page scripts

Public responses no longer say what serves them. **Everyone is signed out once after this upgrade**: the session cookie is renamed (`__Host-s` over HTTPS, `s` on plain-HTTP dev), so each person signs in again once. The old `hatamoto_session` cookie is ignored. The admin sets no CSRF cookie; the only cookie like it is the JSON API session cookie, sent at login when `ENABLE_COOKIE_AUTH=true`. It is now its own session kind named `__Host-a` (or `a`), and the admin cookie no longer authenticates `/api/v1`. People who use the API with a cookie sign in again once; the login response carries the `csrf_token` to send in `X-CSRF-Token`.

- `/health` and `/ready` answer `ok` (and `503 not ready`) to anyone; the JSON detail needs an admin session, an `X-API-Key` or a Bearer token. Status codes are unchanged, so container and load balancer checks, `hatamoto healthcheck` and `scripts/ship.sh` keep working.
- `X-Hatamoto-Renderer` is gone, and the shipped Caddy config strips `Server`, including on Caddy's own error pages. Check a deployed site with `deploy/test-caddy-headers.sh`. A Caddy file you copied earlier needs `header -Server` added by hand.
- New `PUBLIC_API_PREFIX` renames the public forms and page-view endpoints (at least two segments, for example `/x/v1`); the default `/api/v1/public` stays mounted. The theme script follows the prefix. See the [configuration reference](site/operate/configuration-reference.md).
- Plugins are now classed first-party, community or self-built. A community plugin is refused the `site.scripts` grant, and a stored grant is ignored at render. A page that carries a live community script is served in a CSP sandbox (opaque origin), so that script cannot read cookies or call the admin API; the page's own forms and page-view beacon still work (they are answered for `Origin: null` with a page token). No community package can be granted `site.scripts` today.
- Browser acceptance for the sandbox is `scripts/admin-qa/opaque-origin.mjs`, which needs the test-only `hatamoto_qa` build tag (never in a release binary; see `scripts/admin-qa/README.md`).
- `PUBLIC_API_PREFIX` adds a path; it does not hide the default. `/api/v1/public` stays mounted, so a scanner still finds it.
- A CDN or cache rule keyed on the `hatamoto_session` cookie name must be updated to `__Host-s` (or `s` on plain HTTP).
- A browser that still holds a pre-upgrade `hatamoto_session` cookie for a live admin session has that session revoked server-side and both legacy cookies (`hatamoto_session`, `hatamoto_csrf`) expired the first time it visits after the upgrade. The legacy cookie never signs anyone in. Any other legacy value, or a `hatamoto_csrf` alone, gets no response cookie, so the product name is not sent to clients that do not hold a live legacy session. Until that first visit the old session stays valid, up to the 7-day idle limit (or 30 days of age).
- `builder.island` is refused for community packages (grant and render; an island of a community package is dropped even with a stored grant), for the same reason as `site.scripts`: an island is a same-origin script.
- Themes are trusted and outside this boundary: a theme controls every public template and its JavaScript, so install community themes only from sources you trust.
- A no-JS form post from a sandboxed page without a valid token is answered with the usual redirect and `form_error=1` (nothing is stored); the JSON endpoint still answers 403.
- No migration; pages and stored content are unchanged.

**Rollback floor: unchanged.** An older binary reads the database as before. Sessions created under the new cookie names are not recognised by an older binary (it reads `hatamoto_session`), so everyone signs in once more after a rollback. A legacy session is revoked the first time its browser visits after the upgrade, so a rollback does not sign that browser back in; one that has not visited since the upgrade still holds a valid legacy session, and a rollback inside the idle window signs it back in. An older binary answers JSON on `/health` and `/ready`, which `scripts/ship.sh` accepts.

## v1.0.1: Recovery copies live on the server

Unsaved work on a published post or page is now kept on the server, one copy per user and entity, instead of in the browser. It is written by four POST routes (`/entities/{id}/edit/recovery`, `/builder/recovery` and a `/discard` twin of each) and delivered inside the editor page. A copy survives sign-out and follows the user to another device. It is deleted by the user's own save, publish or update, by Discard, after 30 days (prune job), and with the entity or user. Drafts rely on draft autosave. Copies that older versions kept in `localStorage` are removed when the admin loads and are never restored, so a copy that was only in a browser is lost at the upgrade.

## v1.0.1: MCP builder tools

An MCP agent can now read the builder's vocabulary and build or edit a page by ops, with the same checks as the admin builder. New tools: `builder_kinds`, `builder_stylespec`, `builder_design`, `builder_get`, `builder_validate`, `builder_render`, `builder_templates_list`, `builder_template_nodes` (all `read:entities`) and `builder_apply_ops` (`write:entities`). `builder_apply_ops` takes the `version` `builder_get` returned: a stale version is refused with `conflict: ... current version is N`, and a batch with one bad op stores nothing. It runs the validator, the element-setting rules, the slot and block-reference rules and the sanitiser, stores one version ("Edited by <key> via MCP") and can publish. `wrap`, `unwrap` and `duplicate` are available beside the editor's six verbs; omitted node ids are generated and returned. Limits: 500 ops and 1 MiB of ops per call, 2 MiB of rendered output. See [MCP.md](MCP.md#builder-tools) for the tools and an example session that the test suite replays.

- **Fix:** `entities_update` with a `page_doc` now meets the builder's reuse rules too. Before, a `slot` node on a page or a block that embeds itself was stored through MCP although the admin builder refused it; it is now refused with `invalid page_doc: ...`. A client that wrote such a doc through MCP fails from this release (the REST API does not check these two rules yet).
- The admin builder is unchanged: its save, messages and boot data are the same bytes. The shared rules moved into `internal/entity`; the kinds boot JSON and the template node reader moved into `internal/builder`. No migration, no new dependency.
- Known limits: the version check and the write are not one atomic step (two writers in the same few milliseconds can both pass, as in the admin builder); pages that still have only the legacy `page_sections` layout, posts and people are refused by the builder tools (`not_builder:`); only tree templates are offered.

## v1.0.1: Element settings in the builder

Buttons, images, containers and galleries get the settings Elementor users expect. **Anchor** gives an element a public `id` (link to it with `#anchor`; the Link field suggests your pages and the page's anchors). **Accessible name** and **Tooltip** set `aria-label` and `title`. Links have **Open in new tab** (always `noopener noreferrer`) and **Nofollow**, **Sponsored** and **User generated content**. Images have a link, a **Caption** (a `figure`) and **Lightbox**, which a gallery can switch on for all its images; a container can be one big link. Duplicate or reserved anchors, a link plus a lightbox on one image, and a linked container with a button, form, menu or other link inside are refused on save with the reason.

- Images from the media library now carry `width` and `height`, so layout is reserved before they load (measured CLS 0 under a throttled cold load; the same page without the attributes shifts 0.41). This is the one change to existing live pages: library images gain the two attributes. Photos that carry an EXIF rotation (phone photos taken sideways) still reserve the unrotated box and shift once.
- A page with a lightbox loads one hashed script, `/builder/lightbox.<sha8>.js` (no inline code; the dialog opens on a plain click, Esc closes, Tab stays inside, arrows move through a gallery, focus returns; without script the image links to the file). Pages without a lightbox load no extra script; `public_builder_js_scripts` stays 0.
- The widget lint now fails a `target=_blank` link without `noopener` and a link inside a link.
- A plugin widget that declares `preset` or `navlabel` is refused at install ("property name reserved") instead of panicking. A new install that declares `anchor`, `aria` or `tip` is refused too; a package already installed keeps working: the builder skips that element setting for the widget, so its own prop is untouched, and logs a warning (`plugin widget declares props the builder now uses`) at startup.
- Fix found on the way: the default theme's hidden light/dark toggle took no space and pushed the header nav 58 px sideways when the script showed it, a layout shift on every page; it now keeps its box while hidden (CSS only).
- Pages that use none of this are byte-identical in output and storage; goldens unchanged except the new `settings` page. No migration.
- Admin JS: the inspector's element settings are one lazy chunk; builder first paint is 85,152 B gz (cap 89,255; target 85,300), total 187,271 B gz (cap 220 KiB). Budgets re-baselined with reason "builder-e6-element-settings".

**Rollback floor: this release, for pages that use any element setting.** An older binary rejects the new props: the public page renders an empty body and the admin shows the page as broken (saves refused with 422 `invalid_page_doc`). Before a rollback, remove `anchor`, `aria` and `tip` (any kind), `target` and `rel`, `href` on a container or image, `caption` and `lightbox` from every page, block, part and saved version that must keep rendering (BUILDER.md, "Rollback floor for element settings").

Deferred: custom `data-*` attributes and `lang`, art-direction image sources, lightbox for video, links on list items and icons, popups, anchors on theme sections and blocks, a smooth-scroll script (use `scroll-behavior` in the theme CSS).

## v1.0.1: Inline rich text in the builder

Headings and text can be formatted where they sit on the page. Double-click one: a bar offers bold, italic, underline, strike, code, link (with an Open in new tab option) and Clear; Ctrl/Cmd+B, I, U and K work too, Enter finishes, Shift+Enter adds a line break in a text, Esc restores. Pasted text keeps only those marks. The inspector's Text field for a heading or text is a small editor with the same marks, in step with the canvas, usable by keyboard and at phone width.

- Storage: formatted text is the new `html` prop of `heading` and `text` (at most 20,000 characters); the plain text stays in `text`. It is sanitised on save and again at render: `strong em b i u s code br a` only, `javascript:`, `data:` and `//host` links dropped, `rel="noopener noreferrer"` on every new-tab link. A bound text wins over `html`. The version diff shows tag-stripped text with a "formatting changed" note.
- Typing sends no `patch` to the preview, so the caret does not move; keystroke handling measured at p95 under 2 ms on a 60-node page.
- Fixes found on the way: clicking a theme component's field on the v2 canvas threw an error and did nothing; it now selects the component and focuses the field in the inspector.
- Pages without formatted text are byte-identical in output and storage; goldens unchanged. No migration.
- Admin JS: the bar, link dialog, inspector editor and component field jump are lazy chunks; builder first paint is 85,617 B gz (re-baselined from the 85,000 B target by the review fixes). The canvas bridge is 14,078 B gz.

**Rollback floor: this release, for pages with formatted heading or text.** A node that carries `html` cannot be read by an older binary: the public page renders an empty body and the admin shows the page as broken. Before a rollback, remove `html` on pages that must keep rendering: press Clear in the bar (a text with a line break keeps `html` until the break is deleted) or send the page_doc through the API with `p.html` removed; the no-JS outline cannot remove it.

## v1.0.1: Builder direct manipulation

Work on the page itself. A right-click on the canvas or a structure row, Shift+F10 or the menu key opens an element menu (copy, cut, paste after or inside, duplicate, rename, wrap, unwrap, copy and paste style, delete). Copy and paste go through the system clipboard, so an element copied on one page pastes into another; the server validates and re-ids what is pasted (`POST /admin/entities/{id}/builder/paste`, writes nothing). Ctrl or Cmd plus click and Shift plus click select several elements for delete, duplicate, hide, wrap and copy in one undo step. F2 or a double-click renames a row (shown in the structure and canvas tags, never on the public page). The **Add section here** bars open a picker of layouts (1 to 4 columns, 33/67, 67/33, 2×2 grid). The selected element has a move handle on the canvas, and **History** (Ctrl+H) jumps to any earlier step of the session. See [builder-reference](site/admin/builder-reference.md) and [BUILDER.md](BUILDER.md#direct-manipulation-builder-e4).

- Fixes found on the way: empty layout cells are now visible and clickable in the editor; the first native element added to a page drawn from v1 sections re-renders the frame so it gets its layout CSS; the move handle on a v1 section moves the whole section and works when pressed before the page has finished loading; the add-section button's accessible name now contains its visible text.
- Pages without a renamed element are byte-identical in output and storage; goldens unchanged. No migration.
- Admin JS: the menu, clipboard ops, layout picker, history panel, drag and banners are lazy chunks, so builder first paint stays at 82,725 B gz (cap 85,000 B) and the total is 170,376 B gz (cap 220 KiB). Budgets re-baselined with reason "builder-e4"; no cap raised.

**Rollback floor: this release, for pages with a renamed element.** A node that carries the new `navlabel` prop cannot be read by an older binary: the public page renders an empty body and the admin shows the page as a broken doc (saves refused with 422 `invalid_page_doc`). Nothing is rewritten by the upgrade; clear the names (Rename, empty value) on pages that must keep rendering before a rollback. Everything else here is client-side or writes nothing.

Deferred: dragging several elements at once, editing the styles of several elements together, and history that survives a reload.

## v1.0.1: Builder inspector controls

The Style tab's fields are now real controls: lengths have a number field, a unit menu and a slider; colours are a swatch with a palette popover (site colours, custom colour, hex); Spacing is a box model with a link toggle per ring; every row shows a set-here dot, a source label (Local, Preset, Inherited) and a Reset; groups are collapsible and show a dot when something inside is set. A slider drag is one undo step. Keyboard: Tab wraps inside the colour popover and Esc returns to the swatch. See [builder-reference](site/admin/builder-reference.md) and [BUILDER.md](BUILDER.md#style-controls).

- Style keys, validation, the document and the compiled CSS are unchanged; goldens are byte-identical. No migration.
- Admin JS: the reuse UI, shortcut sheet, component fields and preset panel moved to lazy chunks, so builder first paint is smaller (81,658 B gz, cap 89,255 B) while the total grows with the new controls (155,644 B gz, cap 220 KiB).

**Rollback floor: unchanged.** No document-model change; an older binary reads every page this release saves.

## v1.0.1: Builder states (hover, focus, pressed, parent hover)

The Style tab gets a State switch: Normal, Hover, Focus, Pressed and, for an element with a parent, Parent hover. Every state has its own values per device, shown on the canvas while selected (editor only). New style keys: Transform (`tx ty sc rot skx sky torigin`), Filter (`blur bright contrast sat gray hue bblur blend`) and Transition (`trans tdur tease tdelay`). Transitions apply only for visitors who have not asked for reduced motion. A hover-lift card is Shadow Small, Transition Transform and shadow, and on Hover Move Y `-4px` and Shadow Large.

- Documents that use none of the new keys compile to byte-identical CSS. No migration.
- Cascade: a Hover value set on Desktop still applies on a phone while hovering (set the Phone Hover value to change it); a preset's Hover beats the element's own Normal value; Parent hover beats the element's own Hover. See [BUILDER.md](BUILDER.md#states).
- The style presets page lists only Normal keys and notes a preset's state styles; saving it keeps them.
- Versions diff names states ("style Shadow (Hover, Tablet)").
- Budgets re-baselined with reason "builder-e2-states" (see the budget history); no cap raised.

**Rollback floor: this release.** A page, section template or style preset with a state key (`base:hover`...) or a transform, filter or transition key cannot be read by an older binary: it rejects the key (`unknown breakpoint` for a state key, verified against the previous parse path) and the page renders an empty body publicly and is refused with 422 `invalid_page_doc` in the admin, as in the Style depth rollback note below. Nothing is rewritten by the upgrade; remove the new keys from pages that must keep rendering before a rollback.

## v1.0.1: Builder style depth (StyleSpec v2)

The builder's Style tab goes from 27 to 77 keys: margins with `auto` and negative values, size limits, aspect ratio and image fit, `position` including `sticky` with offsets and stack order, typography (font, weight, line height, letter spacing, case, decoration), borders (width, per side, style, colour, per-corner radius), a background image and gradient, opacity, `display`, grid placement and gaps. Raw CSS is still never accepted: every key is a token, a listed option or a bounded pattern, and the same validation applies over REST, MCP and the admin (`GET /admin/builder/stylespec` lists them).

- Show on one device: `hide` plus `display` on a narrower breakpoint. Phone-only is hide at Desktop and show at Phone.
- Documents that use none of the new keys compile to byte-identical CSS. No migration; nothing changes until a page uses a new key.
- The style presets page now lists only the keys a preset sets, with an Add style row.
- Admin JS: first paint +381 B gz (cap unchanged), total +1955 B (the labels are in the lazily loaded Style chunk). Budgets re-baselined with reason "builder-e1-style-depth". New metric `page_css_allstylekeys_gzip` (cap 8 KiB).

**Rollback floor: this release.** A page, section template or style preset that uses a new key, or a new value of an old key (`ta: justify`, `dir: row-reverse|column-reverse`), cannot be read by an older binary. The older binary validates styles whenever it parses a doc: the public page renders an empty body (and logs it), the admin shows the page as a broken doc and refuses saves with 422 `invalid_page_doc`, and a preset loses only its entries with new keys (a preset with only new keys is ignored but stays stored). Nothing is rewritten by the upgrade, so going forward again restores the pages, but saving the Style presets page on the older binary permanently deletes the new keys from presets that mix old and new keys. Remove the new keys from a page before rolling back if it must keep rendering. See [BUILDER.md](BUILDER.md#stylespec).

## v1.0.1: AI analytics in the admin sub-sidebar

AI analytics is now five sections (Overview, Crawlers, Content, Referrals, Health) plus a page per agent, in the admin sub-sidebar like Settings and Theme. Old `?tab=` and `/pageviews` links redirect. The date picker can compare with the previous period. Chart.js is no longer shipped: the charts are drawn by the admin's own SVG modules, which makes the admin download about 208 KB smaller.

## v1.0.1: Default theme layout options

- Hero: optional `stripLabel` and `stripItems[]` show a labelled row of short items between the buttons and the media. Nothing changes for heroes that do not set them.
- Split: optional `panelHeight: match` stretches the code panel to the height of the text column above 960px. The default (`auto`) is unchanged.
- Process steps: `layout: cards` now stays inside the container width on every site. Before, the cards ran wider than the rest of the page. Below about 1248px the only difference is the side padding.
- Admin: the items of a tag strip (and the hero strip) are now edited one per line in a textarea, so an item can contain a comma. Before, the comma separated field split `htmx admin, no Node` into two items on save. Existing content is unchanged. A theme can use this for its own string arrays with `"x-hm-field": "lines"`.
- The strip label is now linked to its list (`aria-labelledby`) in the hero and the tag strip.

## v1.0.1: Pages published from the CLI show up without a restart

A page or menu written by another process (`hatamoto entity create --publish`, an import, the scheduled-publish worker, another replica) now clears the running server's page cache. Previously the server kept serving the old cached pages (for example a header without the new page) until the cache entry expired.

How it works: a migration adds `hatamoto_content_changes`, an append-only log. Triggers on `hatamoto_entities`, `hatamoto_menus` and `hatamoto_menu_items` add one row per writing transaction, only when a statement changed rows. Each server polls the log every 3 seconds (every second when `ENVIRONMENT` is not `production`) and clears its page cache when a new committed row appeared. An isolated change shows within about one poll interval (3 seconds). While changes keep arriving (an import) it clears at most once per five polls, so a change can take up to about 15 seconds to show, and once more when they stop. There is no setting; nothing to run after the update.

- Cost: one insert per writing transaction (no row lock shared between writers; rows older than a day are deleted) and one small read per server every few seconds. A transaction that stays open longer than a day and then commits is not noticed.
- A server that has not had the migration applied logs one warning and does not poll.
- Not covered: redirects (read live, as before), settings, terms, authors, media, forms, schemas, themes and plugins changed in another process. With several replicas those still reach the other replicas when the cache entry expires (`HATAMOTO_PAGE_CACHE_TTL`).
- The cache lifetime and cache headers are unchanged.

## v1.0.1: Theme directory section

A new core section type, "Theme directory", shows the themes of your signed registry
(`HATAMOTO_REGISTRY_URL`) as cards with a screenshot, inside the normal site theme.
It is served at `/themes` from the same cached registry read as the plugin directory,
with the same unavailable message when the registry cannot be reached.

Themes are submitted by pull request: add `manifests/themes/<name>.json` with
`archive_grant: true`, an allowed license, and a source that is either a repository on
any https git host (pinned to a 40 character commit) or an https archive pinned by
`sha256`. A screenshot (`"screenshot": "assets/<file>"` in `theme.json`) is required
for registry themes. Authors check a theme with `hatamoto theme check ./mytheme --registry`
and repack and sign a pinned author zip with `hatamoto theme pack --archive F --sha256 H`
(`theme pack` reads the zip; it does not build one).

## v1.0.1: Plugin scripts need the site.scripts permission

Plugins' browser JavaScript (`assets/plugin.js`, `render.head` script tags) and plugin sections/partials with scripts now need the `site.scripts` permission. After updating, a plugin that ships a script stops running it until its author lists `site.scripts` and you grant it under Plugins > Permissions. Nothing is granted automatically. Stylesheets are unaffected. The permission is part of SDK 0.12.0 (Hatamoto v0.31.0). Hosts from v0.30.0 already enforce it, whatever `sdk` range the plugin declares; this is a behaviour change that should have been announced with a notice, see [STABILITY.md](../STABILITY.md).

## v1.0.1: Security hardening for self-hosters

- **Trusted proxies default to loopback only.** `X-Forwarded-*` headers are believed only from `127.0.0.0/8` and `::1`; private ranges are no longer trusted. A proxy on another address, and every Docker deployment (a host proxy reaches the container from the bridge gateway), must set `HATAMOTO_TRUSTED_PROXIES`. Until then every visitor looks like one client and the log shows a one-time warning. See [Trusted proxies](site/operate/configuration-reference.md#trusted-proxies).
- **`HATAMOTO_AGENT_RANGES=off`** stops the daily download of AI-crawler IP ranges. Crawler hits are then verified from stored ranges and reverse DNS. See [Outbound connections](site/operate/outbound-connections.md).
- **Setup code rule.** `HATAMOTO_SETUP_CODE` must be at least 12 characters and not a trivially repeated pattern. A fresh install with a weaker code refuses to start; an install that already has users only logs a warning.
- **CSRF token never in a URL.** Multipart admin forms send it in the `X-CSRF-Token` header or as the first form field; a token in the query string is never accepted.
- **Archive import and `/media`.** An imported file must match the media allowlist (files that do not are skipped with a warning), and `/media` serves types outside the allowlist as downloads in a sandbox.

## v1.0.1: Plugin versions and updates in Admin > Plugins

Every plugin in the list now shows its version. When the registry has a newer one
the row gets **Update to vX**, one click, and your granted permissions stay as they
are. An update that adds permissions shows **Review update to vX** and the names it
adds, and opens the usual permission prompt. **Update all (N)** at the top updates
every plugin that needs no review, one after the other, skips the ones that do
(it names them), and stops at the first error. An update that asks for more
reach (other signer, new allowed hosts, any-address fetching, site scripts, an
older version) is never applied without your confirmation, from any button. With no
registry set up, or one that cannot be reached, the list shows no update controls.

## v1.0.1: Plugin directory section

A new core section type, "Plugin directory", shows the plugins of your signed
registry (`HATAMOTO_REGISTRY_URL`) as cards inside the normal site theme: header,
footer, light and dark. Add it to any page in the builder. The registry is read on
the server with the same trust and checks as Admin > Plugins > Browse registry and
cached for 3 minutes; pages with the section are cached for at most 60 seconds, so a
publish shows within about 5 minutes. If the registry is unreachable or expired the
section shows a short unavailable message and the page still answers 200.

`hatamoto registry page` stays for operators without a CMS page, and
`make registry` builds the static page only with `REGISTRY_PAGE=1`.
`scripts/publish-registry.sh` uploads `registry/plugins/` only when it exists.
The Caddy example no longer serves `/plugins` statically: it is proxied to the app.

## v1.0.1: one page model (breaking changes)

`attributes.page_doc` is now the only page body model. The v1 `page_sections` list is a frozen, read-only legacy key.
No migration; public HTML and the public pages JSON are unchanged.

* **API and MCP: 422 `page_sections_removed`.** Sending a *changed* `page_sections` for a page that has a `page_doc`
  is refused (REST `422 {"code":"page_sections_removed"}`, MCP the same sentence). Send `attributes.page_doc`. Sending
  the stored or derived `page_sections` back (read-modify-write) is accepted and writes nothing. The former 409
  `builder_layout` is gone. `page_doc` together with a different `page_sections` stores the doc and ignores the sections.
* **Convert once.** A create or update that carries `page_sections` for a page without a doc converts it to a
  `page_doc` (a deprecation warning is logged). This window ends in a later release; move integrations to `page_doc`.
* **Nothing rewrites `page_sections`.** The stored key is carried forward unchanged. The public pages JSON, plugin
  host entities and `before_save` hook input show `page_sections` derived from `page_doc` at read time. A hook that
  changes `page_sections` has the change discarded (with a warning); changes to `page_doc` are kept.
* **The classic section editor is removed.** Every page opens the builder; a page that only has `page_sections` opens
  on its in-memory conversion and is stored on first save. The `POST /admin/entities/{id}/edit` section form, its
  preview variants and `pageeditor.js` are gone. A damaged `page_doc` shows a recovery screen.
* **Section ids are not repaired.** Creating or updating a page with `page_sections` whose ids are duplicate or contain
  anything but letters, digits, `-` and `_` (max 64) now fails with 422 `invalid_page_doc` instead of being stored as
  is; send a `page_doc`. A stored page like that opens a recovery screen in the admin (`hatamoto builder convert
  --entity ID` names the problem) and is never blanked.
* **CLI.** `hatamoto builder convert --revert` is removed (exits 1). `serve` logs how many pages still lack a
  `page_doc`; run `hatamoto builder convert --dry-run --verify-render`, then `hatamoto builder convert`.
* **Seeds.** The setup wizard's home page and the starter pages are stored as `page_doc`.
* **Rollback floor: v0.27.0.** An older binary cannot read `page_doc`. Because `page_sections` is no longer updated,
  a rollback binary shows the last mirror, which can be older than the doc. Convert (`builder convert`) before relying
  on the new behaviour, and keep a backup.

## v1.0.1: Webhooks are built in

Outgoing webhooks are a core feature again, reversing the webhooks half of
v1-19. Search Console stays a plugin. Receiver contract and setup:
`docs/WEBHOOKS.md`.

**What you get**

- Settings > Webhooks (owner only) to add, pause, test and delete webhooks, replace
  a secret and read the delivery log. No plugin to install or grant permissions to.
- Delivery can be faster: the job runs every 10 seconds, where the plugin's cron
  ran every minute. Body, headers, signatures and secrets are unchanged for
  receivers; delivery is still at least once.

**Upgrade steps**

1. Run the migration with `hatamoto migrate` (`202610251000_webhooks_core`). It
   creates the core tables, copies subscriptions still waiting in
   `hatamoto_plugin_handover` and deletes those rows. The table stays: v0.27.0
   still deletes from it when a plugin is uninstalled.
2. On the first start the server copies the subscriptions (ids and secrets
   included) of an installed webhooks plugin into core, then uninstalls the plugin
   with its data. If the copy fails the plugin is kept and the copy retried at
   the next start. Pending deliveries and old delivery history are not copied.
3. Rolling deploy: stop the old instances first. An event handled by an old
   instance while the new one retires the plugin may be lost: its queued
   plugin deliveries are dropped with the plugin's schema, and once the old
   instance unloads the plugin nothing listens there. Queued plugin
   deliveries are never carried over.
4. SDK surface change: the `handover.list` and `handover.ack` host functions are
   removed, and with them the exported constants `sdk.FnHandoverList` and
   `sdk.FnHandoverAck` in `hatamoto.dev/sdk`; an out-of-tree plugin that
   references them stops compiling. Only the old webhooks plugin used them.
5. Subscriptions are imported **paused** when the plugin was not really sending
   (disabled, signer no longer trusted, or not granted all of `db`, `http.fetch`
   and `http.fetch.any`), and for rows from the old
   hand-over table unless they were created within the hour before the migration
   (a direct jump from the pre-plugin core keeps them live). Resume them in
   Settings > Webhooks.
6. Only a first-party `webhooks` plugin is moved. One that is unsigned,
   third-party or signed by your own registry key stays installed and
   untouched; Settings > Webhooks says so. Recreate its subscriptions there,
   then uninstall the plugin (the name is reserved for installs only).
7. `Down` refuses to roll back while any webhook exists. A binary-only rollback
   to v0.27 stops all webhooks: subscriptions now live in core and the plugin is
   gone. Reinstalling the plugin gives an empty one; re-create the subscriptions.

**Pending contract:** the next minor drops `hatamoto_plugin_handover`
(`-- hatamoto:contract unused-since v0.27`). Nothing in this release reads it.

## v1.0.1: Plugin directory

**Upgrade steps**

None. The registry index stays at version 1; the new fields are optional and
older servers ignore them.

**What changed**

- `hatamoto registry index` can add optional `title`, `author`, `source`, `commit` and
  `tier` to each entry (`--meta F`, a JSON file keyed by package name) and refuses
  duplicate names, non-https sources and commits that are not 40 hex characters.
- New `hatamoto registry page <registry.json> [--out F]` renders the signed index
  as a static, self-contained plugin directory page. It refuses an unsigned,
  altered, expired or untrusted index.
- `make registry COMMUNITY_DIR=...` also builds approved community plugins from
  pinned commits, and writes `registry/plugins/index.html`. See
  `docs/PLUGINS_WRITE_AND_SUBMIT.md` and `registry/README.md`. Registry
  operators: a plain `make registry` now refuses to run unless `COMMUNITY_DIR`
  or `FIRST_PARTY_ONLY=1` is set, so a publish cannot silently drop the
  community plugins.

## v1.0.1: People replace authors

**Upgrade steps**

1. Three migrations run with `hatamoto migrate` (`202610231000`, `202610231005`,
   `202610231010`). They add columns and a table, make a person for every author
   and re-point the posts. Nothing is dropped: `hatamoto_authors` and
   `author_id` stay, so rolling back to the previous binary keeps every byline
   (`docs/UPGRADES.md`, People).
2. A site with its own content type slugged `person` must rename it first; the
   backfill refuses to run against it and says so.
3. Each user is sent once to "Complete your profile" (name and photo) at the next
   sign-in.

**What changed**

* Bylines, feeds, JSON-LD (`Person`, Article `author`), the author box and the
  author page come from people. A person is hidden everywhere public until they
  switch **Public profile** on. The site organisation can be credited instead.
* **People** screen under Entities: add, search, filter by team, merge duplicates.
* The built-in `person` type can gain fields and have its address, archive title
  and breadcrumb label changed in Settings > Entity types; its core fields are
  locked. Changing a type's address pattern writes 301s from the old paths.
* Themes: `.Entity.Author` has `.JobTitle`, `.IsOrg`, `.SameAs`; the person page
  is the `author` layout; `query` can list the team with `attr on_team`.
* REST `PATCH /api/v1/entities/{id}` and MCP `entities_update` set the byline
  (`byline_person_id`, `byline_org`).
* WordPress import creates people (not public); export/import carries
  `hatamoto_user_people`, and old archives get people on import.
* `/api/v1/authors` is deprecated and only edits the rollback mirror.

## v1.0.1: Page cache controls in the admin

**Upgrade steps**

1. Migration `202610211000_page_cache_settings` runs with `hatamoto migrate`. It
   adds five columns to `hatamoto_site_config`. Defaults keep today's behaviour:
   cache on, lifetime from `HATAMOTO_PAGE_CACHE_TTL` (or 5 minutes), no size limit,
   preload off.

**What changed**

- New owner-only Settings > Performance screen: page cache on or off, lifetime, max
  size in MB, Clear cache, Preload now and a scheduled preload, with live page count
  and approximate size. Changes apply immediately. See `docs/ADMIN.md`.
- A lifetime saved in the admin wins over `HATAMOTO_PAGE_CACHE_TTL`.
- Saves, clears and manual preloads are recorded in the admin audit log.
- With `HATAMOTO_WORKER=off` scheduled preload is unavailable; Preload now works.

## v1-19: Search Console and webhooks became plugins

**Upgrade steps**

1. Migration `202610201100_webhooks_to_plugin` runs with the usual `hatamoto
   migrate`. It moves your webhook subscriptions (secrets included) to the core-only
   table `hatamoto_plugin_handover` and drops `hatamoto_webhooks` and
   `hatamoto_webhook_deliveries`. API keys lose the `read:webhooks` /
   `write:webhooks` scopes. Delivery history is not carried over.
2. Install the **webhooks** plugin (Admin > Settings > Plugins; it is in the default
   registry, signed by the built-in first-party key) and grant its permissions,
   including `http.fetch.any`. The plugin imports the subscriptions on its first
   cron run (within a minute). Until it is installed nothing is delivered, and
   events before the import are not delivered to the old subscriptions.
3. Install **searchconsole** the same way if you used Search Console, enter the
   Google client ID and secret in its settings and connect again (tokens were not
   migrated).
4. The migration's `Down` refuses to run while subscriptions are still waiting in
   `hatamoto_plugin_handover`; installing the plugin empties the table.

**For webhook receivers** (details in `examples/plugins/webhooks/README.md`)

- `X-Webhook-Signature` is unchanged, so existing verification keeps working.
  New: `X-Webhook-Signature-V2` (`t=<unix>,v1=<hex>`, HMAC of `<unix>.<body>`) for
  replay protection.
- `tenant_id` is gone from the payload; `X-Webhook-Timestamp` is now the attempt
  time (unsigned), not the scheduled time.
- Custom headers cannot override `Content-Type`, `User-Agent` or hop-by-hop headers.
- New subscriptions need `https://` (plain `http://` is a per-subscription opt-in).
- Delivery happens within a minute of the event (cron), requests time out after at
  most 5 seconds, and delivery is at-least-once: de-duplicate by `X-Webhook-Delivery`.

**For operators and plugin authors**

- New permission `http.fetch.any` for `allowed_hosts: ["*"]`; `*` only reaches ports
  80 and 443 (list `*:<port>` for others). A plugin update that adds hosts or
  `http.fetch.any` needs confirmation and clears its grants, like a signer change.
  Install and update audit entries record `allowed_hosts`.
- `http.fetch` is capped per plugin (default 600 requests a minute,
  `HATAMOTO_PLUGIN_FETCH_PER_MINUTE`).
- `HATAMOTO_TRUST_FIRST_PARTY=false` drops the built-in first-party signing key.
- `hatamoto registry index --valid-days` accepts 1 to 180 only.
- Write-only plugin settings render as password inputs that never show the stored
  value; a "clear" box (or `null` in the JSON API) removes it.
- New host functions `handover.list` / `handover.ack` (permission `kv`).
- Search Console's token encryption protects the plugin's schema, not a full
  database dump or backup (the key material lives in the same database).

## v1-15: Next admin removed (breaking API changes)

* **`POST /api/v1/auth/login`** no longer returns `tokens` (`access_token`,
  `refresh_token`). The body is `{ user, session_token, tenants }`;
  `session_token` is an opaque server-side session (30 days absolute, 7 days
  idle) sent as `Authorization: Bearer <session_token>`. With
  `ENABLE_COOKIE_AUTH=true` the HttpOnly session cookie and the CSRF cookie are
  set as well. JWTs are no longer accepted anywhere.
* **Removed**: `POST /api/v1/auth/refresh` and `POST /api/v1/auth/register`.
  Create users with `hatamoto user create` or the admin; use API keys (`nxk_` prefixed, scoped) for programmatic access.
* **`POST /api/v1/auth/logout`** revokes every session the request presents
  (bearer and cookie).
* **No CORS**: the JSON API is same-origin only. Cross-origin integrations call
  it from a server with an API key. `CORS_ALLOWED_ORIGINS` is ignored.
* **`JWT_SECRET`** is now documented as the server secret and keeps working;
  `HATAMOTO_SECRET` is the preferred name and wins when both are set. The
  derived keys are unchanged for the same value.
* **Deploy**: one Go-only image and one process (`hatamoto-api`); `hatamoto-web`,
  `frontend/` and Node are gone. The image has a `HEALTHCHECK`
  (`hatamoto healthcheck`).
