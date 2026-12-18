---
title: What does not come across from WordPress
nav_title: Not imported from WordPress
description: What the WordPress importer leaves behind, such as shops, page-builder layouts, some forms, plugin data and themes, and what to do about each.
---

This page lists what the WordPress importer does not bring over, so you can plan for it before you move. What it does import, and how, is in the [WordPress import reference](wordpress-import-reference.md); to run an import, follow [Import a WordPress site](wordpress-import.md). The scan report names most of these for your site before anything is written.

## Overview

| WordPress has | What happens | What to do |
|---|---|---|
| Comments | Imported from a WXR export file, with their status, threading and dates (see [the import reference](wordpress-import-reference.md)). A live (REST) import brings none. Pingbacks, trackbacks, empty comments, comments over 16 KiB and comments without a usable email are skipped. Importing never turns comments on. | Import a WXR file to keep them, then turn comments on in the site settings when you want them. |
| Shop (WooCommerce) and events | Orders and coupons are skipped. Products and events come across as plain pages of a custom type (text and images only: no prices, cart, stock or event dates logic). Core has no shop; the early first-party Cart plugin sells products of its own type through Stripe and does not read WooCommerce data. | Deselect those types in the scan, or delete them after the import, and keep the shop where it is or rebuild it on the Cart plugin. |
| Page-builder layouts (Elementor, Divi, WPBakery, Avada, Beaver Builder, Bricks, SiteOrigin Page Builder, Kadence Blocks, Spectra, GenerateBlocks) | Elementor and Divi layouts become pages in the Hatamoto page editor (Elementor exact from a WXR file, approximated over REST; widgets without a match keep their text and are listed). WPBakery content is converted to plain HTML (headings, images, buttons, raw HTML, map links) and only the layout is lost, a small loss in the report. For Avada, Beaver Builder, Bricks, SiteOrigin Page Builder, Kadence Blocks, Spectra and GenerateBlocks the text is kept, the layout is not rebuilt, and the page is listed for review. From an export file, Kadence buttons and SiteOrigin widgets other than text (buttons, images) are missing, because WordPress stores them as block settings or shortcodes rather than HTML; an import from the site's address keeps them. | Check the converted pages, and rebuild the others in the page editor using the imported content. |
| Forms: Contact Form 7 | The forms become Hatamoto forms with the WordPress slug, and `[contact-form-7 ...]` in a body is replaced by `[form slug=...]`. They come from a WXR file, or over REST when the import signs in with an application password that can read the plugin's forms. The first mail sets the notification: its recipient, its subject and a reply-to that names an email field. A custom mail body and Cc or Bcc are not carried, and the report says so. Quiz, captcha and conditional add-on rules are dropped and listed in the report. Past entries are not imported. | Check the recipient under Forms, then send a test entry. |
| Forms: Gravity Forms, WPForms, Ninja Forms | The forms become Hatamoto forms: read over REST where the plugin exposes them, from an export file you add on the import options page (up to 8 files of 1 MiB), or rebuilt from the public page when no other source has them. The first notification that mails you or a fixed address comes across with its recipient, subject and reply-to; other notifications, the confirmation mail to the visitor and custom mail bodies do not, and the report lists them. A form rebuilt from the page has no notification settings, so its notices go to the site admin. Past entries come across from Gravity Forms, and from Ninja Forms when its export file is added, when the import reads the site's address with the application password. Entries of Contact Form 7 and WPForms forms, and of forms that are not imported, stay in WordPress, and the report says so. | Check the recipient under Forms, then send a test entry. Upload the export file when a form could not be rebuilt from the page. |
| Forms: Formidable, Fluent Forms, Forminator, Everest Forms, MetForm, MC4WP, the Kadence Blocks and Spectra form blocks, and any other form in a page | The form markup, shortcode or block is removed and reported under **Pages to review** ("form removed: Forminator", or "another form plugin" for a form the import cannot name). Search forms are left alone. | Recreate the form with Hatamoto forms. |
| Other shortcodes | Removed from the text and listed in the report. | Replace each with a block, a plugin or plain content. |
| User accounts and passwords | Not imported. Authors become people (author pages), not sign-in accounts, and are not public until you switch Public profile on. | Invite your editors from Settings > Users. |
| Theme and customizer settings | Not imported, except Additional CSS: the live custom CSS comes across into Theme > Additional CSS. Parts that are refused, such as `@import`, are kept there as a comment and listed in the report. | Pick or build a [theme](../themes/index.md). Add fonts under Theme > Colours and fonts > Fonts. |
| Custom fields (ACF) | Imported from a WXR file with field group definitions: see [Custom fields (ACF)](wordpress-import-reference.md#custom-fields-acf). ACF options pages are not imported. A live (REST) import brings no ACF values. On posts and pages the values are kept as data, without editor fields. | Check the report for lines marked Partly or Skipped. |
| Plugins and their data | Not imported, except ACF custom fields, the form plugins above, the Redirection plugin's rules (read from the site with the application password, or from its export) and the redirect exports of Rank Math and Yoast Premium. The rest are listed as unsupported. | Look for a Hatamoto [plugin](../plugins/index.md), or do without. |
| Widgets and sidebars | Not imported. | Add the same content to your layout parts or sections. |
| Revisions | Not imported; the importer skips revision posts. | Keep a WordPress export as your archive. |
| Synced patterns (reusable blocks) | Copied into each page and post that uses them. The copies are not linked, so a change to one does not reach the others. The report lists each pattern. | Edit each copy, or rebuild the pattern once as a block in the page editor and place it where it was. |
| Public pages in other languages of a multilingual site (WPML, Polylang) | Every language is imported and tagged with its locale. An item is public only if its locale is one of the site's public locales (Settings > Locales); otherwise it is stored but not public. Items in other languages get no redirects, and links to them are not rewritten. | Add the languages you want public in Settings > Locales before or after the import. |
| Private and password-protected content | Imported as drafts, never published. | Review each draft and decide. |
| SEO plugin data beyond title, description, canonical, noindex, nofollow and social image | Not imported. The separate X (Twitter) title, description and image of a page are among them: the page shares its social title, description and image on X too. | Check the pages that matter in the SEO panel. |
| Plain-permalink URLs (`?p=12`) | The content imports, but old URLs are audited from the sitemap only. | Check the URL audit report and add redirects for any that are missing. |

## Before you cut over

1. Run a scan (`--scan-only`, or the wizard's scan page) and read the plugins, page builders and shortcodes it lists. Those are the pages that will need hands-on work.
2. Open every page the report marks low fidelity and compare it with the old site.
3. Run the URL audit and fix every URL it flags. Old addresses are the part of a move that costs you search traffic if they break.

## Related

- [WordPress import reference](wordpress-import-reference.md)
- [Redirect rules](redirect-rules.md)
