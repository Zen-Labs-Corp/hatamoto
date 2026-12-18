---
title: Hatamoto for WordPress users
nav_title: WordPress
description: How WordPress concepts map to Hatamoto, and what the importer brings across and leaves behind.
---

Most of what you know from WordPress has a direct match in Hatamoto. This page maps the concepts, shows what a template looks like, and covers what the importer brings across and what it leaves behind. Terms such as content type, section and plugin are explained in [How Hatamoto works](../concepts/how-hatamoto-works.md).

## What stays familiar

Editors still have pages and posts, drafts and scheduled publishing, categories and tags, menus, a media library, forms, users with roles, and an SEO panel on every page. The admin looks different, but the work is the same.

Developers see more change. PHP becomes HTML templates in Go's template language, the template hierarchy becomes a short lookup chain, and plugins become sandboxed WebAssembly modules that can do only what the owner allows.

## Concept map

### For editors and owners

| WordPress | Hatamoto |
|---|---|
| `/wp-admin` | A private admin address, unique to your install, such as `/k7qm-x2rf-9tdc`. Print yours with `hatamoto admin-url`. |
| Block editor, Elementor, Divi | The page builder: navigator, live preview, inspector, per-device styles |
| Reusable block, synced pattern | A block (stays linked to its source) or a template (a one-time copy). An import copies each synced pattern into the pages that use it, and the copies are not linked |
| Post type, Custom Post Type UI | Content type, made in the admin under **Settings > Entity models > Entity types**. Pages, posts and people come built in |
| Categories, tags, custom taxonomies | Terms of a kind: category, tag or any kind you name |
| Custom fields, ACF | Fields on the content type, built in, with no plugin. ACF values come across in a WXR import |
| WPML, Polylang | Locales, built in: **Settings > Locales**, linked translations and hreflang |
| WP REST API, WPGraphQL | The REST API, the read-only public content API and MCP, for every content type. There is no GraphQL |
| Customizer | **Theme > Colours and fonts**, and Site styles in the builder |
| Widgets and sidebars | Layout parts (header, footer, single, archive) built in the builder |
| Yoast, Rank Math | Built in: the SEO panel, sitemaps, JSON-LD, `robots.txt` and `llms.txt` |
| Contact Form 7, Gravity Forms | Forms, built in, with spam protection and a submissions inbox |
| Redirection plugin | **Settings > Redirects**, built in |

### For developers

| WordPress | Hatamoto |
|---|---|
| Theme folder, `style.css` header | Theme folder with `theme.json` |
| Template hierarchy | Lookup chain: `single-<schema>`, then `single`, then `page`, in your theme first, then the built-in theme |
| Child theme | Every theme falls back to the built-in theme, so ship only the files you change |
| `header.php`, `footer.php` | Partials in `partials/` |
| Gutenberg block (theme-supplied) | Section: a template in `sections/` plus a field schema in `schemas/` |
| `WP_Query` | `query (dict "schema" "post" "limit" 5)`, or `recent "post" 5` |
| `wp_nav_menu()` | `menu "header"` |
| `add_action`, `add_filter` | Plugin hooks: actions react to events, filters change values |
| `functions.php`, a plugin | A plugin: a WebAssembly module, written in Go or another language, in a sandbox |
| `wp_options` | Plugin settings and the plugin's own Postgres schema, which cannot read core tables |
| WP-Cron | Plugin cron jobs, run by the server's own scheduler |
| REST API | `/api/v1/...`, plus an MCP endpoint (`/mcp`) for AI tools |

## The same template, side by side

A list of the five newest posts:

::: tabs
@tab Hatamoto

```html title="layouts/home.html"
{{define "content"}}
<ul>
  {{range recent "post" 5}}
    <li><a href="{{.URL}}">{{.Title}}</a></li>
  {{end}}
</ul>
{{end}}
```

@tab WordPress

```php title="front-page.php"
<?php $q = new WP_Query(['posts_per_page' => 5]); ?>
<ul>
  <?php while ($q->have_posts()) : $q->the_post(); ?>
    <li><a href="<?php the_permalink(); ?>"><?php the_title(); ?></a></li>
  <?php endwhile; wp_reset_postdata(); ?>
</ul>
```
:::

## Bring your site across

The importer reads your live WordPress site, using an application password, or reads an export file. It only reads from the old site (it sends GET and HEAD requests) and never changes it. It scans first and reports what will come across before it writes anything.

::: steps
1. **Scan.** Open **Settings > Tools > WordPress import**, then select **Scan the site**. The report shows counts, your permalink structure, the plugins it noticed, and the expected fidelity of each item.
2. **Import.** Choose content types, menus, drafts and images. Copy your WordPress permalinks, so most old addresses stay exactly the same.
3. **Check every old address.** The URL audit lists each old address and whether it answers directly or forwards once with a 301.
:::

## What comes across

| Item | Result |
|---|---|
| Posts, pages, media, menus, authors | Imported |
| Categories and tags | Imported |
| SEO plugin title, description, canonical address, noindex and social image | Imported |
| Comments, ACF fields | Only from a WXR export file |
| Contact Form 7, Gravity Forms, WPForms and Ninja Forms | Imported as Hatamoto forms, with the recipient, subject and reply-to of the first notification. Past entries come across from Gravity Forms and Ninja Forms, read with the application password |
| Elementor and Divi layouts | Converted to pages in the page builder |
| WPBakery layouts | Converted to plain HTML, with the layout lost |
| Avada, Beaver Builder, Bricks, SiteOrigin, Kadence Blocks, Spectra and GenerateBlocks layouts | Text kept, page listed for you to rebuild in the builder |
| Synced patterns (reusable blocks) | Copied into each page and post that uses them, not linked; the report lists each one |
| WooCommerce orders and cart | Not imported. Core has no shop; an early first-party Cart plugin sells with Stripe |
| User accounts, plugins, widgets, revisions | Not imported |

[What the importer does not bring across](../migrate-contribute/wordpress-not-imported.md) lists every item with what to do about it.

## Next

- [Import from WordPress](../migrate-contribute/wordpress-import.md): every screen of the import, step by step.
- [Build your first theme](../themes/your-first-theme.md): start from the built-in theme and override.
- [Keep old links working after a move](../migrate-contribute/redirects-after-migration.md): redirect rules after a move.
