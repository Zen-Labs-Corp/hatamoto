---
title: Write a language pack
nav_title: Language packs
description: Translate the public core text and the built-in theme's strings into one language, check the result and package it as a signed file.
next: ../admin/localization.md, translate-theme-strings.md
---

A language pack is one file that holds the translated words Hatamoto prints on public pages for one language: form messages, comment screens, labels such as "Breadcrumb". In this guide you write a pack for one language tag, check it against the core, and package it so a site owner can install it. Anything you leave out shows in English.

## Before you start

- A Hatamoto binary you can run (`hatamoto version` prints a version) and the English catalog of the release you target: `backend/internal/i18n/catalog/public.en.json` in the source tree. Run `hatamoto i18n extract` in `backend/` to write it fresh.
- A signing key from `hatamoto keys generate --name mykey`, unless the site owner allows unsigned packages. The test site must trust that key before you install: `keys generate` prints a public key and a line `HATAMOTO_TRUSTED_KEYS=<public key>`. Set that variable on the server (several keys are separated by commas or spaces) and restart it. Without it the install is refused with "package is signed by a key you do not trust". An unsigned pack is refused with "this package is not signed" until the owner allows unsigned packages.
- A test site you can sign in to as an owner, with the language added under Settings > Locales.

## Steps

### Create the files

1. Make a directory for the pack, with a `catalog` folder inside:

   ```bash
   mkdir -p fr/catalog
   ```

2. Add `fr/language-pack.json`. The tag is the language, optionally with a region, in its canonical form (`fr`, `fr-CA`). The format is the catalog format this core reads, which is 1:

   ```json
   {"tag": "fr", "version": "1.0.0", "format": 1}
   ```

3. Copy the English catalog to `fr/catalog/public.json` and change `"locale": "en"` to `"locale": "fr"`. Every entry in the file is a string you can translate.

### Translate

4. Replace each `text` with your translation. Keep placeholders such as `{label}` and `{n}` exactly as they are, because a text with different placeholders is ignored. An entry shaped like this stays valid:

   ```json
   {"id": "core.breadcrumbs.label", "text": "[fr] Breadcrumb"}
   ```

5. For a string with plural forms, put the forms your language needs in `plural` (`zero`, `one`, `two`, `few`, `many`) and the remaining form in `text`. If a language needs a form you leave out, that string shows in English.
6. Leave a `text` empty to keep English for that string. A text is 1 to 1,000 characters. It cannot hold `<` or `>`, control characters, or hidden direction and zero-width characters. That includes the left-to-right and right-to-left marks (U+200E and U+200F), which are refused. You do not need them: the page direction follows the script of your tag.
7. Optional: entries named `theme.default.<key>` translate the strings of the built-in theme. They apply only while the built-in theme is active. A custom theme keeps its own strings. The keys are listed under **Theme > Strings** while the built-in theme is active; once the pack holds one `theme.default.` entry, `hatamoto i18n check` lists the rest as `missing`. For these strings the owner's text for the page's locale wins over the pack, and the pack wins over the owner's text for the site's default locale. For core text the owner's own text always wins.

### Check, pack and install

8. Check the pack against this core:

   ```bash
   hatamoto i18n check ./fr
   ```

   ```text
   fr (version 1.0.0, format 1)
   public: 118 of 120 translated
     missing  core.form.too_short (placeholders)
     missing  core.comment.site_team
   built-in theme: not covered
   ```

   `public: not in this pack` appears instead when the pack has no `catalog/public.json`. Each `missing` line is a string that will show in English. A `stale` line is an entry whose optional `source` no longer matches the English text it came from. An `extra` line is an ID this core does not know, which install drops. The command exits 2 when it lists anything and 0 when the pack is complete. It needs no database and does not check the signature.

9. Build the package:

   ```bash
   hatamoto i18n pack ./fr --key mykey.key
   ```

   The command writes `fr-1.0.0.hmp`. Without `--key` it prints an `UNSIGNED` warning.

   Bump `version` each time you rebuild: installing the same version again asks for confirmation, like an older one.

10. Install it. In the admin, open **Settings > Locales**, find the **Language packs** card and press **Install a pack**. Or run the command on the server:

    ```bash
    hatamoto package install ./fr-1.0.0.hmp
    ```

    The admin card takes a file only. The command takes a file or a URL. Install by registry name is not available for language packs, and the upload under Plugins or Themes refuses them.

## Check it worked

- The Language packs card lists the pack as `fr`, with its version, its signer and a percentage in the **Public text** column. A public page in the `fr` locale of your test site now shows your text where you translated it.
- If you see `catalog format 2, this core reads 1`, the pack was written for a newer catalog format. Set `format` to 1 in `language-pack.json` and in each catalog file, or use a release that reads the newer format.
- If install refuses a text because of a hidden character, delete the character and type the text again. Copying from a document can bring in marks you cannot see.
- If the card shows **Not loaded**, the site uses English for that language until the pack loads. The usual causes are a signer the site no longer trusts, a bad signature, or unsigned packages that are no longer allowed. The server log line `packages: language pack not loaded` gives the reason. `hatamoto i18n check` does not check signatures, so it finds only problems in the content.

The full rules for tags, limits, plural forms and the optional `source` hash are in [Packages](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/PACKAGES.md#language-packs). Installing, updating and removing a pack from the admin is covered in [Localization](../admin/localization.md).
