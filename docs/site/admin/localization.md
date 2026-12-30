---
title: Localization
nav_title: Localization
description: Serve your site in one or more locales: the site language, Settings > Locales, language texts and packs, visitor entry, theme strings and region page conversion.
---

This page describes how one Hatamoto site serves one or more **locales**, where a locale is a language with an optional region, such as `fr` or `fr-CA`. Owners set it up. To translate the words a theme prints, follow [Translate theme strings](../themes/translate-theme-strings.md). To install a ready-made translation of the core text, see [Language packs](#language-packs).

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

## Overview

A new site has one locale: its site language. Settings > Locales lets an owner add more. Each locale has its own copy of the pages, served under its own address prefix, and only the locales you switch on are public.

Hatamoto keeps one install as one site. [ADR 0003](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/adr/0003-public-locales.md) amends ADR 0002, which had limited an install to one language; since v1.0.4 the public locales replace that rule.

Hatamoto does not translate content for you. You write each locale's pages yourself, or make draft copies to start from. The admin itself is in English only, whatever locales the site has.

Only owners can change anything on this page. Editors can link translations of an entry to each other.

## Site language

The **Language** field is under **Settings > General** (`<admin>/settings/general`), in the identity card. It is the main language of the site, as a code such as `en` or `fr-CA`. It sets:

| Where | What it holds |
|---|---|
| The `lang` attribute of the `<html>` tag | the language of the page |
| JSON-LD (structured data for search engines) | the `inLanguage` value |
| RSS and Atom feeds | the feed language |

On a site with several locales, each page uses its own locale for `lang` and `inLanguage`. The feeds stay single and use the site language.

When the site has more than one locale, the site language is the default locale, and it must be one of them. If it is not, the settings page says "This language does not fit your locales". Changing the language does not translate or move any content. See [Site language](../getting-started/site-language.md) for the single-locale view.

## Locales

Open **Settings > Locales** (`<admin>/settings/locales`). The page lists your locales in the order of the language switcher and of the hreflang links. **hreflang** links are tags in a page's head that tell search engines which other locales have the same page.

### Add a locale

1. Press **Add locale**. The **Add a locale** dialog opens.
2. Enter a **Language and region**. A code such as `fr` covers every region. Add a region, such as `fr-CA`, for one country.
3. Optionally set the **Address prefix** and a **Display name**. Without a prefix, the locale uses its full code in lower case, so `fr-CA` becomes `fr-ca`.
4. Leave **Public** off until the locale is ready. A new locale is hidden by default.
5. If the site already has content, choose **Start with** to make draft copies of the home page and the pages in your header menu. The copies are drafts, so nothing is published.

A hidden locale answers "not found" at its address, and it is left out of sitemaps, hreflang links and visitor entry. Nothing is public until you switch it on.

### Manage a locale

Each row has a menu with these actions, shown when the site has two or more locales. Not every row has every action: the default locale's row has no **Make public**, **Hide from visitors** or **Remove**, and the first and last rows lack **Move up** and **Move down** respectively.

| Action | What it does |
|---|---|
| **Edit** | Change the address prefix, display name, countries and the **Public** switch. The code of the locale never changes. |
| **Move up**, **Move down** | Change the order of the switcher and of the hreflang links. |
| **Make public**, **Hide from visitors** | Switch the locale on or off. |
| **Remove** | Take the locale out of the list. Its pages stop being reachable, but they are not deleted. |

Changing an address prefix moves every page of that locale to the new address. The default locale is always public and cannot be removed. To remove it, first change the site language. The locale chosen as **Default for search engines** cannot be removed either, until you pick another one in **Addresses and search engines**. When only one locale is left, the site is a single-locale site again.

### Addresses

The default locale has no prefix, so its pages keep their addresses. Every other locale uses its prefix as the first part of the address, for example `/fr/about` for a locale with the prefix `fr`. A site with one locale has no prefix at all.

## Addresses and search engines

This tab is always listed, but its three settings appear only once the site has two or more locales. Before that it shows "Add a second locale first". The settings are:

| Setting | What it does |
|---|---|
| **Give the default locale its own address prefix too** | Off keeps the default locale at the root of the site. |
| **Default for search engines** | The locale shown to visitors who match no language, known as `x-default`. **Automatic** picks from the available translations. Hidden locales are not offered. |
| **Sitemap file names** | **Group** or **Legacy** naming for the per-locale sitemap files. |

For what the sitemap files contain, see [Sitemaps](../ai-seo/sitemaps.md).

## Visitor entry

The **Visitor entry** card on the Locales tab sends visitors who open your home page to the locale that suits them. It appears only on a site with two or more locales, and it is off by default. While it is off, nothing changes.

When it is on, a visitor who opens `/` or one of the entry paths you list gets a temporary redirect to the right locale. Hatamoto picks the locale in this order, and the first match wins:

1. The visitor's saved choice, a cookie called `hm_locale` that the language switcher sets.
2. The old cookie you name in **Old cookie name (optional)**, read only when the visitor has no saved choice. It should hold a locale's address prefix.
3. The visitor's country, taken from the header that a CDN adds to each request (`CF-IPCountry` or `CloudFront-Viewer-Country`), matched against the **Countries** of each public locale.
4. The default locale.

Hatamoto does not read the browser's language header and does not look up IP addresses itself. Without a CDN country header, or without countries on your locales, visitors land on the default locale. A hidden locale is never picked.

The card has two more fields. **Send visitors of / to their locale** is the main switch. **Keep visitors in their locale** adds the locale to links that point to other pages.

The language switcher link has the form `/locale?l=<prefix>&to=<path>`. It sets the saved choice and works even when visitor entry is off.

## Theme strings

Themes print some words of their own, such as button labels. An owner translates them under **Theme > Strings** (`<admin>/theme/strings`), one tab per locale. A blank text falls back to the default locale's text, then to the theme's own text. The rules for what a string may hold are in [Translate theme strings](../themes/translate-theme-strings.md).

## Facts from another entry

A fact (see [Edit a page](page-editor.md#insert-a-fact-from-another-entry)) shows the value of the picked entry in the language of the page being shown. If that entry has no translation in the page's language, the site's default language is used. If it has neither, the fact shows nothing. A Fact block formats numbers for the page's language; dates use English month names in every language.

## Business details

Each locale can have its own business details, such as an address and phone number, under **Settings > Locales > Business details**. The site name, logo and tagline are not per locale. See [JSON-LD](../ai-seo/json-ld.md) for how the details reach search engines, and [Site language](../getting-started/site-language.md) for the API.

## Language texts

Public pages print a few words of their own, such as the consent banner buttons and the "required" note on forms. An owner translates them under **Settings > Locales > Language texts** (`<admin>/settings/locales/texts`), one tab per locale.

Each row shows the string ID, the English text and a field for your text. Leave a field blank, or type the English text again, to go back to English. Some strings hold a placeholder such as `{label}`. Your text must keep the same placeholders as the English text. A text may not contain `<`, `>` or `&`.

Some strings have one text per plural form, and the page lists the forms the locale uses. For `fr` that is `one` and `other`.

The **Import catalog file** page takes a catalog file of up to 4 MiB for one of your locales. The import is all or nothing: if any row is refused, the page lists the problems (up to 20) and saves nothing. An import never deletes a saved text.

A saved change shows on public pages at once. Other servers pick it up within 60 seconds. Every word the core prints on public pages is in this list, except the texts under What stays English.

The consent banner's saved title and text (Settings > Consent) count as the text for every locale that has no text of its own. The Language texts page shows the English default `Cookies on this site` for `core.consent.title`, while the site shows the saved title.

### What stays English

These texts are not in the list, because a visitor does not read them on a public page or because a program matches them.

| Text | Why |
|---|---|
| Admin screens and their messages, including the consent settings checks | Admin text comes in a later phase |
| The past view bar and its refusals | Only an owner sees them |
| Draft previews, admin address pages and theme previews | Only an owner sees them |
| Builder canvas placeholders such as "No items match" or "Form not found" | Only the builder shows them |
| JSON error codes and messages of the form API and the consent record | Clients match the `code` and the status. Field messages and the form's 422 message are translated |
| Plain status bodies on machine paths (feeds, sitemaps, `robots.txt`, AI files) and when no theme can draw the page | Crawlers, feed readers and monitors read them |
| Refusals of private media, form file and preview share links | The same plain 404 every time, by design |
| Emails: the form confirmation and comment emails | Email text is not part of the core catalog, so language packs do not cover it |
| A new form's default success message and the starter text of form templates | They are saved into your form. Edit them there |

### Notes for translated sites

- A reply from a staff account with no name is stored with the "Site team" text of the page's locale at the time of posting. Match staff replies by their role, not by their name.
- Plain error bodies follow the locale of the page the request came from (the `Referer`). Scripts and monitors should match the status code, not the text. The "password is not right" sentence on the site access page is the exception: it follows the site's default language.
- The consent script URL carries `?v=` and `l=` and sends no `Vary` header. A cache in front of the site must keep the query string in its key.
- Your text for `core.form.required_mark` also becomes the `title` of the `abbr` after required labels, and `core.form.honeypot` becomes the hidden spam-trap label. A stylesheet that selects `abbr[title="required"]` stops matching once you change or translate `core.form.required_mark`. Until then it keeps matching.
- The theme switch button takes its dark label from the theme string `theme_toggle_dark` (Theme > Strings) and its light label from `core.theme.mode_light` (Language texts). Translate both.

## Language packs

A language pack is a file that holds the translated core text for one language. Installing one gives your public pages that language without you typing each string under Language texts. Packs are written by others; to make one, follow [Write a language pack](../themes/write-a-language-pack.md).

Owners manage packs on the **Language packs** card of **Settings > Locales** (`<admin>/settings/locales`). The card lists each pack with these columns:

| Column | Shows |
|---|---|
| Language | The language and its tag. A **Not loaded** badge means the site uses English instead. The note under it says only that English is used (or that the pack could not be read just now); the reason is in the server log as `packages: language pack not loaded`, often a signer that is no longer trusted or unsigned packages that are no longer allowed. |
| Version | The installed version. |
| Signed by | The signer, or an **Unsigned** badge. |
| Public text | The share of the public core text the pack translates, with an **N outdated** badge when some entries were translated from older English text. Their text still shows. |
| Admin text | **In use** when the pack carries admin text that matches this version, with the share it covers; **Not used** when none of it matches. Users pick their admin language on their profile, and the owner sets the default under **Settings > Locales**. |

To install a pack, press **Install a pack** and upload the file (up to 8 MiB). Each row has **Update**, which takes a new file for the same language, and **Remove**. There is one pack for each language tag. Installing a higher version replaces the installed one. The same version, an older one, or a file signed by someone else asks you to confirm first. Removing a pack takes its text away: core text in that language falls back to English or to your own edits, and your pages do not change. A running server applies a change within seconds. The unsigned opt-in and the trusted signers are the same as for plugins and themes.

For core text, a pack never overrides your own text. For a page in `fr-CA` the core text is the first of these that exists: your text for `fr-CA`, your text for `fr`, the pack for `fr-CA`, the pack for `fr`, English. A pack for a base language is used only when the script matches. If the locale of a page is written right to left, the page gets `dir="rtl"`; the tag decides that, not the pack. Admin pages follow the admin language: a right-to-left admin language mirrors them. The text fields of an entry (title, body, excerpt and the type's text fields) follow the entry's locale instead.

A pack for the built-in theme can also carry that theme's strings. They show only while the built-in theme is active. For them your text for the page's locale wins over the pack, and the pack wins over your text for the site's default locale (see [Translate theme strings](../themes/translate-theme-strings.md)). Packs do not translate emails, admin screens or custom themes. On this card a pack is uploaded as a file; `hatamoto package install` also takes a URL. There is no install by name and no list of available packs in the admin, and the upload under Plugins or Themes refuses a language pack. The full format is in [Packages](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/PACKAGES.md#language-packs).

## Convert region page trees

Some sites keep each region in its own page tree, such as `/fr/...` and `/it/...`, each with a region attribute on its pages. The converter turns those trees into real locales without changing any public address.

The **Moving from region page trees?** note appears on the Locales tab only when the site has no locale list yet and its pages look like region trees. Its **Convert region pages** button opens the converter, which is for owners only. It works in four parts:

1. **Plan**: write or generate a plan that names the locales. **Suggest** proposes one and **Dry run** checks it. Nothing is saved yet.
2. **Report**: shows whether the plan is OK to apply. The report blocks the plan if any public address would change.
3. **Apply**: needs your password and a typed word. The change runs as one step, all or nothing.
4. **History**: lists past conversions, each with **Revert**. A revert is refused if the converted pages were edited afterwards.

The converter is meant to run once, before the site has a locale list, and you can revert it. Back up the site first. The command line has the same converter as `hatamoto locales convert`. The full reference is [Converting region page trees to locales](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/LOCALE_CONVERSION.md).

## Limits and errors

| Case | What happens |
|---|---|
| A hidden locale | Its address answers "not found" until you switch **Public** on. |
| One locale only | The visitor entry card and the Addresses and search engines tab have nothing to do. |
| Removing the default locale | Refused. Change the site language first. |
| Removing the locale set as **Default for search engines** | Refused. Pick another one in **Addresses and search engines** first. |
| Adding a locale twice | Refused with "That locale is already on your site." |
| Installing a pack for a tag that is already installed | A higher version replaces it. The same or an older version asks you to confirm. |
| A pack written for another catalog format | Refused. The message names both formats: "This pack is written for catalog format 3. This core reads format 1." |
| Admin language | English only. |
| Machine translation | Not provided. |
| Feeds | One feed per site, in the site language. |
| Conversion plan | Needs 2 to 32 locales. |

## Related

- [Site language](../getting-started/site-language.md): what the language setting changes.
- [Translate theme strings](../themes/translate-theme-strings.md): translate a theme's own text per locale.
- [Write a language pack](../themes/write-a-language-pack.md): build a translation of the core text for one language.
- [Sitemaps](../ai-seo/sitemaps.md): per-locale sitemap files.
- [JSON-LD](../ai-seo/json-ld.md): business details in structured data.
- [Roles and permissions](roles-and-permissions.md): who may open Settings.
