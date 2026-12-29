---
title: Site language
nav_title: Site language
description: What the site language setting changes, how it relates to locales, and the business details you can set over the API.
---

Every Hatamoto site has one site language, and a site can also serve more locales. This page explains what the language setting changes, how it relates to locales, and how to set business details over the API. You choose the language in the setup wizard; see [First run](first-run.md).

## The design in short

One install is one site, with one database. The site language is the main language of that site. To serve more languages or regions, an owner adds locales under Settings > Locales; see [Localization](../admin/localization.md). The architecture decision behind that, ADR 0003, amends ADR 0002, which had set a rule of one language per install that no longer holds.

What this means:

- A site with one locale has one set of settings, one set of menus and one set of content.
- A site with several locales keeps a copy of the pages for each locale, and the site language is the default locale.
- Backup and restore cover the whole site: one database is one site.

## The language setting

The site has one `language` setting. It holds a BCP 47 language tag such as `en`, `fr` or `pt-BR`. The default is `en`. You choose it in the setup wizard and can change it later under Settings.

The value is validated when you save it. Anything that is not a recognisable tag is rejected with "Choose a language". It is stored in its canonical form, so `pt-br` becomes `pt-BR`.

The setting feeds three things:

| Where | Effect |
|---|---|
| `<html lang>` | The language attribute on every public page of a one-locale site. With several locales, each page uses its own locale. |
| JSON-LD | The `inLanguage` property in structured data, by the same rule. |
| Feeds | The language declared by the site's feeds, which always use the site language. |

Because it only sets metadata, changing it does not translate or move any content. It tells browsers, search engines and screen readers what language your pages are written in. On a site with several locales, the language is the default locale and must be one of them.

### Related settings

Public contact details sit beside the language in the same site settings and appear in the Organization JSON-LD:

| Setting | Meaning |
|---|---|
| `phone` | A contact phone number. |
| `business_hours` | Opening hours as text. |
| `address` | A postal address. |
| `legacy_wp_redirects` | Switch on the built-in WordPress redirects. Default off. In the admin: **Forward old WordPress addresses** in Settings > General > URLs. |

Owners can read and change these over the API with `GET` and `PATCH` on `/api/v1/settings/site`, as well as in the admin.

### Business details over the API

The same endpoint carries the business details that Settings > Locales > Business details edits:

| Field | Meaning |
|---|---|
| `business_profile` | The default locale's business, as one object. It is also the organisation and the fallback for the other locales. It holds the locale-only fields too: `office` (true when the default locale's pages print a local business), `business_type`, `country_name`, `image`, and the latitude, longitude and map address. |
| `locale_profiles` | An object of cards for the other locales, keyed by language tag such as `fr-CA`. The default locale's tag is never in it. |

`GET` returns both. `PATCH` follows the same rules as the other fields:

- A field you leave out stays as it is.
- `business_profile` is replaced whole: send every value you want to keep.
- A tag in `locale_profiles` replaces that locale's card, and the default locale's tag is refused, because that locale's business is `business_profile`. Write it there. The answer is 422 with `fields` naming the tag and the message `The default locale's business is business_profile; write it there.` Changing `language` and the cards in one request works: the new default locale's card is folded into `business_profile` first, and the cards of the same request are applied after the fold. `null` deletes the card, and so does an empty object `{}`. Tags you leave out are untouched.
- An unknown key anywhere in a profile is refused.
- On a site with several locales, each tag must be in the locale list once this request's `locales` change is applied. A tag that is not listed is refused. A site with one language has no other locale, so it takes no card in `locale_profiles`. A card that is still stored for a locale you removed shows up in `GET`, and `null` deletes it.
- A card can carry `no_inherit`, a list of the field keys (such as `phone` or `opening_hours`) that the card deliberately leaves empty instead of using the default locale's value. Only fields that normally inherit are accepted, each at most once, and the default business refuses it. A field in `no_inherit` that you then give a value should be taken out of the list; `GET` returns the key as stored.
- A profile that does not validate answers 422 and nothing is saved. The body names each field by its path:

```json
{"error":"validation failed","fields":{"locale_profiles.fr-CA.services.0.url":"Enter a full web address starting with http:// or https://, or a path starting with a single /, such as /services/seo."}}
```

Inside `business_profile` (the default locale's business), `phone`, `hours_note` and the address `street`, `city`, `state`, `postal_code` and `country` are always replaced by the `phone`, `business_hours` and `address` settings above, even when those are empty. Set those settings instead. The structured `opening_hours` is not replaced.

```bash
curl -X PATCH https://example.com/api/v1/settings/site \
  -H "Authorization: Bearer <owner-session-token>" \
  -H 'Content-Type: application/json' \
  -d '{"locale_profiles":{"fr-CA":{"address":{"street":"1 Example Street","city":"Sample City"},"catalog_name":"Services","service_provider":true,"services":[{"name":"SEO","url":"/services/seo","price_min":"2000","price_max":"50000","unit_text":"MONTH"}],"additional_properties":[{"name":"Recommendation score","value":"9.6","min_value":"0","max_value":"10"}]}}}'
```

A card is replaced whole, so this example sends the locale's office address too. `GET` the card first and send it back with your changes, or a field you leave out is removed, and a card without a street or city removes the locale's office. A card without an office still sets `catalog_name`, `service_provider` and `additional_properties` for that locale's pages.

Only owners can use these fields. The JSON-LD page shows [what each field prints](../ai-seo/json-ld.md).

## Page addresses

Public URLs are built from content. On a one-locale site, and for the default locale without a prefix, they look like this:

| Content | URL |
|---|---|
| A page with slug `about` | `/about` |
| A post with slug `hello` | `/blog/hello` |
| The home page | `/` |

How an entity type maps to a URL is data held in its schema, not code. The default for pages is `/{slug}` and for posts `/blog/{slug}`. You can change a schema's pattern, for example to nest pages by their parent. See [URL patterns](../ai-seo/url-patterns.md) for the token syntax. Other locales add their address prefix in front, for example `/fr/about`; see [Localization](../admin/localization.md).

## Sites that once had region prefixes

If your database came from an earlier Hatamoto that used language or region path segments, the upgrade did the clean-up for you. Every old address of the form `/<prefix>/page` now answers with a permanent 301 redirect to its new path, so bookmarks and search results keep working. Those redirects are ordinary rows, so you can review them in the redirects screen; see [Media, menus and redirects](../admin/media-menus-redirects.md).

To keep region prefixes as real locales instead, see the region page conversion in [Localization](../admin/localization.md).

For a site imported from WordPress, the built-in rules for old WordPress URL shapes (`legacy_wp_redirects`) are on after the first import into an empty site; switch them with **Forward old WordPress addresses** in Settings > General > URLs. They are off by default so a fresh install carries no surprise redirects.

## A second language

Add a locale under **Settings > Locales**. Each locale gets its own address prefix and its own pages, and you switch it on when it is ready. [Localization](../admin/localization.md) covers the steps. Hatamoto does not translate your content: you write each locale's pages yourself.

## Writing in other languages

Titles, slugs and body text can be in any script. Search uses a language-neutral Postgres configuration without stemming or stop words, so it needs no per-language tuning. Set `language` to match what you write and everything that reads it will be correct.
