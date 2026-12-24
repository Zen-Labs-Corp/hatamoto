---
title: Import from WordPress
nav_title: Import from WordPress
description: Copy your WordPress pages, posts, images and menus into Hatamoto from the admin, and check that every old address still works.
next: redirects-after-migration.md, wordpress-import-reference.md
---

In this guide you copy a WordPress site into Hatamoto with the import wizard in the admin. At the end your pages, posts, images, menus and authors are in Hatamoto, and you have a report that lists every old address and anything that needs a look.

## Before you start

- A Hatamoto site you can sign in to as an **owner**, the role that can do everything. Only owners see the import.
- Your WordPress site, still online. The import reads from it; it never changes it.
- One of these from WordPress:
  - A WordPress username with an **application password**, a separate password WordPress makes for programs. Create one in WordPress under **Users > Profile > Application Passwords**. With it, the import also reads drafts, private posts, menus and settings.
  - Or an **export file** from WordPress: **Tools > Export > All content**. The wizard accepts files up to 256 MB. Images are then downloaded from the addresses inside the file, so the old site must stay online.

  WordPress offers application passwords only on a site served over HTTPS, and some security plugins switch them off. If yours are not available, use the export file.

  If your pages are built with **Elementor**, use the export file. Over the site's address the import reads each Elementor page as the site shows it, and part of the layout is lost: section background pictures, colours and sizes. The export file holds Elementor's own layout. The scan of the site's address says so when it finds Elementor pages.
- If the old site keeps redirects in the **Redirection** plugin and you scan without an administrator's application password, download them first: in WordPress open **Tools > Redirection > Export**, select **Include in export** on **Redirects**, choose the **JSON** format and select **Download**. With the password the import reads them from the site. A redirect export from Rank Math or Yoast Premium works too.
- Optionally, your SEO plugin's settings export, so its title templates, social settings and verification codes come across in full. Where to find it:
  - **Rank Math**: **Rank Math SEO > Status & Tools > Import & Export > Export Settings**. This one file also carries the redirections of Rank Math's Redirections module, so you need no separate redirects file.
  - **Yoast SEO**: **Yoast SEO > Tools > Import and Export > Export settings**, then **Export your Yoast SEO settings**. Yoast shows the export as text in a box: copy all of it. You paste it into the wizard; no file is needed.
  - **All in One SEO**: **All in One SEO > Tools > Import/Export > Export Settings**.
  - **SEOPress**: **SEO > Tools > Export settings** (SEOPress calls its menu SEO).
  - **The SEO Framework** has no settings export. The import reads its settings from the live site.

## Steps

### Scan the old site

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

1. In the Hatamoto admin, open **Settings > Tools > WordPress import** (`<admin>/settings/import/wordpress`).
2. Under **From the site's address**, fill in **Site address**, **WordPress username** and **Application password**. Or, under **From an export file**, choose your file.
3. Select **Scan the site**. The scan reads the old site and writes nothing to your content. If the scan does not finish, the page stays on this step: it says why and keeps the address and username. Fix what it names, enter the application password again (or choose the export file again) and select **Scan the site**.
4. Read the **Scan report**. It shows:
   - How many posts, pages, drafts, images, categories, tags, authors and menus it found.
   - Your WordPress **permalink** structure, the rule WordPress uses to build post addresses, and whether Hatamoto can use the same rule.
   - Plugins it noticed, such as an SEO plugin, a page builder, a form plugin or a multilingual plugin.
   - A **Shop** line for a WooCommerce site. Shop functions do not come across: products become pages without prices or an Add to cart button, the cart, checkout and My account pages are left out, and the shop page is imported as a draft.
   - **Expected fidelity**: the share of items that come across without loss, and each item that does not, with the reason.
   - A warning if the site is in several languages. Every language is imported and tagged with its own locale. Imported items in a language that is not a public locale of your site stay off the public site, and the import never adds locales itself.

You can leave the wizard after the scan. When you open **Settings > Tools > WordPress import** again, a note at the top leads back to the scan report, or to a scan or import that is still running.

### Choose and run

1. Select **Choose what to import**. On **Import options**, pick the **content types**, the kinds of content such as posts and pages, to bring across, and switch **Menus**, **Drafts, private and password-protected content** and **Download images and files** on or off. Further down the same page:
   - **Forms** lists the forms the scan found. WPForms and Ninja Forms forms come across in full only from the plugin's export, so add those files under **Add form exports**. In WordPress, WPForms exports from **WPForms > Tools > Export > Export Forms**, and Ninja Forms from **Ninja Forms > Import / Export > Export Forms**, one file per form. **Also import past entries** copies the entries of Gravity Forms forms, and of Ninja Forms forms whose export file you add, when you scanned the site's address with an application password. The report names the plugins whose entries stay behind.
   - **SEO settings**: keep **Read SEO settings from the live site** on. Under **Plugin settings file** add the settings export you downloaded, or paste Yoast's text under **Or paste the settings text**. **Where to find the settings export** on the page lists the menus above, and the detected plugin's menu is named next to **Detected plugin**.
   - **Redirects**: under **Redirects file**, add the redirect export you downloaded (up to 5000 rules). Rank Math's **Export to .htaccess** file (**Rank Math SEO > Redirections > Export Options**) works too. Skip it when the settings file above is Rank Math's: its redirections are imported from that file. **Check broken internal links on the old site** asks the old site about internal links that no longer answer there and adds a redirect for each one it forwards.
   - **Keep my edits on re-import** matters only for a later re-sync; see below.
2. Under **URL structure**, choose whether to copy the WordPress permalinks. Copying them keeps most old addresses exactly the same. If your Hatamoto site already has content, this choice is not offered: its address rules stay, and every old address that moves gets a **301 redirect**, a permanent forward to the new address.
3. Select **Start the import**. If a file you added is refused, the import does not start and the page says which file and why. The settings and redirects files that were accepted stay picked, each with a **Keep** switch, so you only replace the refused one; form exports have to be added again. The page refreshes by itself while it works. You may close it and come back; **Stop the import** keeps what is already imported, and you can resume later.

### Review the report

1. When it finishes, read the **Report**. It has these parts:
   - **Items that failed**, with the reason.
   - **Pages to review**: pages that came across with some loss, for example a page built with a page builder plugin, whose text is kept but whose layout is not. Each links to its edit screen. A page whose form was imported and put back is not listed. A page that lost a form reads "form removed" when the form could not be imported, so you build it again under **Forms**, or "form not placed" when the form was imported but could not be matched to the page: then put the `[form slug="..."]` it names on the page instead of building a second copy.
   - **Redirects created**: the forwards from old addresses to new ones.
   - **URL audit**: every old address the import checked on this site, and those that do not lead to a page.
   - **wp-content addresses left in the text**: links to old WordPress files, each under the title of its page with a link to edit it. This list should be empty.
2. Open each page under **Pages to review** and fix it in the editor.
3. If media files were not imported (for example too large), raise the limit in **Settings > Media**, then select **Retry failed media** on the report. Pages that used those files link to them after a **Re-sync from the old site**.

### Pick your look

1. Select **Pick your look** under the report. When the scan could read your old site's colours and fonts, the step says **We matched your old site** and offers a theme set up with them; **Preview** opens your home page in that theme.
2. Select **Use selected theme**, or **Keep current theme** to leave the theme as it is. You can change the theme and its settings later.

### Pick up later changes

1. If the old site changes before you switch over, open the finished report and select **Re-sync from the old site**. The address and username of the last import are filled in. Enter the application password again: it is not kept after an import. The scan report then says **This is a re-sync of your earlier import**. A re-sync updates what it imported earlier and never makes duplicates. It overwrites pages you edited in Hatamoto since the import, unless you switch on **Keep my edits on re-import**. A page you changed in the page builder is left alone either way, because the builder layout is what the page shows: make its WordPress changes by hand. The report lists, under **Edits made here**, the pages it overwrote and the pages it left alone. Re-sync only before you switch your domain over.
1. If the old site changes before you switch over, open the finished report and select **Re-sync from the old site**. A re-sync updates what it imported earlier and never makes duplicates. It overwrites pages and menus you edited in Hatamoto since the import, unless you switch on **Keep my edits on re-import**. A page you changed in the page builder is left alone either way, because the builder layout is what the page shows: make its WordPress changes by hand. The report lists, under **Edits made here**, the pages it overwrote and the pages it left alone. Re-sync only before you switch your domain over.
1. If the old site changes before you switch over, open the finished report and select **Re-sync from the old site**. A re-sync updates what it imported earlier and never makes duplicates. It never deletes: posts and pages you removed in WordPress since are listed in the report under **Not in WordPress any more**, for you to delete here. It overwrites pages you edited in Hatamoto since the import, unless you switch on **Keep my edits on re-import**. A page you changed in the page builder is left alone either way, because the builder layout is what the page shows: make its WordPress changes by hand. The report lists, under **Edits made here**, the pages it overwrote and the pages it left alone. Re-sync only before you switch your domain over.

## Check it worked

Open the **URL audit** part of the report. Every old address should be listed as passing: it answers directly, or forwards once with a 301 to a page that answers. Addresses listed as left out on purpose belong to a form plugin's own records, which are not pages; they need nothing from you. Then visit a few old addresses on the new site in your browser and see the right page.

If the audit lists failures, open each one. A common cause is an address the import could not map, such as an old category page you removed. Add a redirect for it as shown in [Keep old links working after a move](redirects-after-migration.md).

If the scan says WordPress refused the import, a security plugin on the old site guards its REST API, the part of WordPress the import reads. Without an application password, fill one in and scan again. If it refuses even with one, switch the plugin's REST API setting off while you import (in All-In-One Security it is called "Disallow unauthorized REST requests"), or use an export file instead.

If the scan fails to reach a site on your own network, such as a test copy at a private address, the wizard cannot read it. An administrator can run the same import from the server's command line with `--allow-private-hosts`; see the [WordPress import reference](wordpress-import-reference.md).
