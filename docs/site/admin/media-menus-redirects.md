---
title: Add media, menus, forms and redirects
nav_title: Media, menus, redirects
description: Upload images, build your site's navigation menu, add a contact form and send an old address to a new page.
next: users-and-api-keys.md, ../migrate-contribute/redirect-rules.md
---

In this guide you do four everyday jobs that affect the whole site: upload an image, build a menu, add a contact form and forward an old address to a new page. Owners and editors can do all of them.

## Before you start

- An owner or editor account. If you are new to the admin, take the [tour of the admin](tour.md) first.
- An image file on your computer, and a page or two already published (see [Edit and publish content](content.md)).

## Steps

### Upload an image

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

1. Open **Media** (`<admin>/media`) and press **Upload**. Choose up to 20 files at once. Each file may be up to 50 MB (audio and video up to 300 MB) unless the owner changed the limits in **Settings > Media** or the server's administrator set `MEDIA_MAX_SIZE_MB`, which then replaces the 50 MB. The upload form shows the limits in force. HEIC and HEIF photos from an iPhone upload too, but they are stored as they are: the library makes no smaller copies and shows no preview, and a public HEIC keeps its location tags. Use JPEG for pictures shown on pages.

2. Open the image you uploaded. Fill in its **Alt text**, a short description for people who cannot see the picture, and a **Caption** if you want one, then save. The library shows a **Missing** badge on every image that still has no alt text. You rarely need the library to insert a picture later: image fields and both editors open it as a picker, with search and an upload button.

### Delete a file

Open a file and choose **Delete**, then confirm. The file moves to Trash and stops being served, so images on pages that still use it stop showing. Its files stay on the server until an owner deletes the item for good or the retention time ends. To bring it back, use **Restore** in **Trash**, see [Restore deleted content from Trash](trash.md).

### Modern image formats and rebuilding

When you upload a JPEG, PNG or WebP image, Hatamoto also makes resized copies at 300, 1024, 1600 and 2400 px, only for the sizes smaller than the original (private images get 300 and 1024 only). It makes WebP copies of them too, and AVIF copies where they are smaller. A copy is kept only when it is smaller than the copy in the original format. Pages send these copies in a `<picture>` element, so browsers that support them use them and all others get the original format. The copies of a WebP upload are real `.webp` files.

1. Open **Media**. The **Image formats** card (owners only) has a switch for WebP copies and one for AVIF copies. Save after you change them.

2. Press **Rebuild copies** to apply the settings to images you uploaded earlier. The rebuild replaces the existing resized copies of every image. Images uploaded before the 1600 and 2400 px sizes existed get them when you press **Rebuild copies**; until then their pages use the copies they have. It runs in the background, so you can leave the page; reload the page to see progress. If the server restarts, the rebuild continues where it stopped.

3. Images that cannot be processed are skipped and listed on the card, up to 20 of them.

### SVG images

You can upload SVG files (up to 512 KB). Hatamoto cleans every SVG before it stores it. It removes scripts, event handlers (such as `onload`), `foreignObject`, links to other sites, `javascript:` addresses and anything else that is not a plain drawing element. After an upload, the page lists what was removed. Hatamoto does not edit or turn an SVG into a bitmap, and it makes no resized copies.

A file that cannot be made safe is refused with the reason and, where known, the line: a `DOCTYPE` or entity declaration, broken XML, a root element that is not `svg`, or a file that is empty once cleaned. Pages show an SVG only through an image tag, and the file is served with a policy that blocks scripts if someone opens its address directly.

### Documents and archives

You can upload Word, Excel and PowerPoint files (`.docx`, `.xlsx`, `.pptx`), OpenDocument files (`.odt`, `.ods`, `.odp`) and ZIP archives, for a booking form or a price list that visitors download. Hatamoto checks that each file is the document its name says, and always sends it as a download, never opened in the browser. Older Office files (`.doc`, `.xls`, `.ppt`) and macro-enabled ones (`.docm` and the like) are not accepted: save them as a PDF or in a current format first. To link one from a page, open the file in the library, press **Copy address** and paste it as the link. The **Documents** tab of the library lists PDF files; other documents are under **All files**.

### Replace a file

Open a file and use **Replace file** to put new bytes at the same address. The id, file name and address stay the same, so pages and links keep working, and resized copies are rebuilt. The new file must be the same kind and have the same extension (a PNG replaces a PNG). The size difference counts against your storage limit. Public pages are refreshed at once, but browsers and a CDN in front of the site may show the old file for up to a day, so purge the CDN if you need it sooner.

### Folders

Files can be grouped in folders, one level deep. A folder name is 1 to 60 letters, digits, spaces, hyphens or underscores, and names are not case sensitive. Tick files in the library, then choose a folder or type a new name next to **Move**. You can also set the folder on a file's own page. Files with no folder are **Uncategorised**. A folder exists while it holds files, so it disappears when its last file moves out. To rename a folder, move all its files to a new name. The library, the picker, the REST API (`folder` on the media list), plugins and the `media_upload` MCP tool all use the same folders.

### Private folders

Owners can make a folder private. Open the folder in the library and choose **Settings**, then tick **Private**. Files in a private folder have no public address, and they do not appear in the picker, the sitemap, exports or the public API. Only a plugin that you have allowed to share private files can send links to them. The permission is called Share private media files by link (`media.private`) and is shown with a "Handle with care" mark when you install the plugin.

If the folder already holds files, a confirm step comes first. It shows how many files will move and lists the pages that use them. After you confirm, each file moves to private storage and its old `/media/` address answers "not found", so images on those pages stop showing. Take them off the pages first, or expect the break. Clearing **Private** later moves the files back, and they get new public addresses; the old ones do not return.

A plugin that holds the same permission can also import a file as private, for example the audio of a gated podcast. That file is private from the start, even when it is in no private folder, and it plays only through a link the plugin makes for each visit. Files you uploaded before stay as they are.

A file in a private folder shows "Private. No public address." in place of its address. You still see it in the library and can preview it there. On object storage, private folders need a media prefix (see [the object storage guide](../operate/media-object-storage.md)). A folder exists once a file is in it, so move a file in first, then open its settings.

The picker inside a PDF widget lists PDF files only. A PDF can be shown in a frame by your own pages but not by other sites, and not by a page served in a CSP sandbox (the editor preview, sites with a community script); those show a link.

### Build a menu

1. Open **Theme > Menus** (`<admin>/theme/menus`) and press **New menu**. Give it a name, such as "Main", and a **Location**: Header, Footer, Sidebar or No location. Your theme decides which locations it shows.

2. Add an item. Give it a **Label**, the text visitors see, and choose what it links to. Tick **Open in a new tab** only if visitors should keep your site open.

   - **Page or post**: type a few letters and pick one of your pages.
   - **Custom address**: any web address or path, such as `https://example.com/shop` or `/contact`.
   - **Category or tag**: the page that lists everything in that group.

3. Arrange the items with **Move up**, **Move down**, **Indent** (put an item under the one above it) and **Outdent**. With JavaScript on, you can also drag an item by its grip (a line shows where it will land), use Alt with the arrow keys, select several items at once, and undo with Ctrl+Z or Cmd+Z. Sub-items move with their parent. Select an item to change its settings in the side panel, and watch the preview follow your changes before you save.

4. Press **Save menu**. The whole menu is saved at once, or not at all if something is wrong.

### Add a contact form

1. Open **Forms** (`<admin>/forms`) and press **New form**. Give it a name, such as "Contact", and press **Create form**.

2. On the **Build** tab, click a field type for each question. For a contact form, add a name (single-line text), an email address and a message (multi-line text), and switch on **Required** where an answer is needed. Press **Save**. The guide [Build a form](forms.md) covers the tab in full.

3. Open the **Settings** tab, fill in the **Success message** and the address in **Email notifications to**. Notification email works only once email is set up (**Settings > Email** or the server's `SMTP_*` settings); see [Set up email](../operate/email.md). Make sure the status is **Active** and press **Save form**.

4. Put the form on a page. In the page builder, add the **form** element and choose your form, or add a contact-form section if your theme has one.

5. Read what visitors send under the form's **Submissions** tab (`<admin>/forms`, open a form, then Submissions). Messages that the spam rules catch are kept with the status Spam; move one back if it was a mistake.

### Forward an old address

1. Open **Settings > Redirects** (`<admin>/settings/redirects`) and press **New redirect**. A **301 redirect** is a permanent forward from an old address to a new one: visitors and search engines that ask for the old address go to the new one.

2. Fill in **From**, the old path such as `/old-services`, and **To**, the new path such as `/services`. Keep **Type** at **301: moved permanently**, then press **Save redirect**.

3. Find addresses that need a redirect. The **404 log** tab lists addresses visitors asked for that do not exist. Each row has **Create redirect**, **Ignore** and **Remove**. The **Explain a URL** tab shows, step by step, what happens to any address you type.

When you change the address of a published page, Hatamoto adds the redirect from its old address for you, so links keep working.

## Check it worked

- Open your site: the menu shows in the location you chose, with your items.
- Open `https://example.com/old-services`: the browser lands on `/services`.
- Send a test message through your form: it appears under **Submissions**.

If the menu does not show, your theme may not print that location: choose another **Location**, such as **Header**, and save again. If a redirect does nothing, check that **From** starts with `/` and matches the old address exactly, capital letters included, and use **Explain a URL** to see which rule wins.

Every setting of these screens is in the [Settings reference](settings-users-email.md). Wildcard redirects and the order in which redirect rules are checked are in [Redirect rules](../migrate-contribute/redirect-rules.md).
