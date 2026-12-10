---
title: Build your first site
nav_title: Build your first site
description: Turn the starter site into a small business site with a services page, a menu, a contact form and your own colours.
next: ../operate/deploy-systemd.md, ../themes/your-first-theme.md, ../ai-seo/overview.md
---

Turn the starter site into a small business site: a services page built in the page builder, a menu, a contact form and your own colours. You need no code. It takes about 30 minutes and starts where the [Quickstart](quickstart.md) ends.

The tutorial has five parts. Each one leaves you with something that works on your site.

## Before you start

- A running site with the starter content, from the [Quickstart](quickstart.md). This page uses `http://localhost:8090` for the site address.
- You are signed in as the owner. If you lost your admin address, print it on the server with `hatamoto admin-url`. In the Quickstart setup, run `docker compose exec hatamoto hatamoto admin-url`.

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

## Part 1: Build a Services page

You make a new page, fill it from a ready-made pattern, change the text, check it on a phone and publish it at `/services`. The **page builder** is the visual editor Hatamoto opens for every page.

::: steps
1. Create the page. Open **Content** (`<admin>/entities`), press **Create** and choose **Page**. One click makes a draft called "Untitled page" and opens it in the page builder.

2. Find the three panes. **Layers** on the left (the Navigator) is the page as a tree of elements. The preview in the middle is the page itself. The Inspector panel on the right holds the settings of whatever you select.

3. Start from a pattern, a ready-made group of elements. On the empty page, the **Start this page** panel shows tiles. Pick **Call to action**, the tile Part 2 turns into a block. Press **Start blank** instead if you prefer to add elements one at a time.

4. Write your own text. Double-click a heading on the page and type. Click outside the text, or press `Enter`, to finish. `Esc` cancels what you typed. To add something new, point between two elements and press the round **+**, or press `/`.

5. Find anything. Press `Ctrl+K` (`Cmd+K` on a Mac) to search elements, patterns, blocks and commands in one box.

6. Check it on a phone. Switch the device control above the preview to **Phone ≤640**. Style changes you make now apply to phones only, so you can try smaller padding on the section.

7. Publish and set the address. Press **Publish**. Then open **More actions** (the three dots), choose **Page settings**, set **Slug** to `services` and save. The slug is the short name in the page's address.
:::

Check it worked: `http://localhost:8090/services` shows your page.

::: details How it works: what the builder saves
The builder stores the page as a tree of elements in Postgres, the database Hatamoto keeps everything in. Every save is kept as a version, which you can open from **More actions > Versions**. When a visitor asks for `/services`, the theme turns that tree into HTML on the server. Visitors get plain HTML and CSS, with no editor code. See the [builder reference](../admin/builder-reference.md) for every control.
:::

## Part 2: Turn the call to action into a reusable block

A **block** is a piece of a page you save once and place on many pages. Edit the block and every page that uses it changes.

::: steps
1. Save it as a block. Select the call-to-action element, open the **Insert** tab and press **Save as block…**. In the window that opens, type "Get in touch" under **Block name** and press **Save block**.

2. Use it on another page. Open the About page from **Content**, open the **Insert** tab and insert the "Get in touch" block.

3. Edit once, change everywhere. Select the block on the About page and press **Edit block (opens in a new tab)** in the Inspector. Change the button text and press **Save block**. Open both pages: they show the new text.
:::

> [!TIP]
> A block stays linked to its pages. A **template** is a one-time copy that you can change freely. Use **Save as template…** when you want a starting point, not a shared piece. Press **Detach** on a block to turn it into plain elements on that page.

## Part 3: Add the page to the menu

The starter site already has a menu in the header. You add Services to it.

::: steps
1. Open the header menu. Go to **Theme > Menus** (`<admin>/theme/menus`) and open the menu whose **Location** is Header. The starter site names it "Header".

2. Add an item. Press **Add**, stay on the **Pages** tab, type "serv" in **Search pages**, tick your page and press **Add selected pages**. Rename the item **Services** if it shows another label.

3. Move it. Drag the item by its grip to second place, after Home.

4. Save. Press **Save**. The menu is saved in one go, or not at all if something is wrong.
:::

Check it worked: reload your site. Services shows in the header and links to your page.

## Part 4: Get messages with a contact form

The starter content already made a contact form. You choose who gets its messages and place it on Services.

::: steps
1. Look at the starter form. Open **Forms** (`<admin>/forms`), open **Contact** and look at the **Build** tab. It has Name, Email and Message fields.

2. Say where messages go. Open the **Settings** tab. Under **Tell your team**, type your address in **Send each one to** (`you@example.com`), press Enter after it and press **Save**. Leave it empty to use the address in **Settings > Email**. The form keeps each message under **Submissions** either way, but sending email needs email to be set up first.

3. Put it on Services. Open Services in the builder, add the **Form** element at the bottom, and choose **Contact** in the **Form** setting of the Inspector. Press **Update**.
:::

Check it worked: send a test message from `http://localhost:8090/services`. It appears under the form's **Submissions** tab.

## Part 5: Make it yours

::: steps
1. Change the site colours. In the builder, open **More actions > Site styles**. Change **Brand**, **Background** and **Text**, pick the corner sizes and press **Save site styles**. Every page picks it up. Only owners see **Site styles**.

2. Change the fonts. Open **Theme > Colours and fonts** (`<admin>/theme/colours`) to choose the **Heading font** and **Body font**, then press **Save colours and fonts**.
:::

## What you built

| What | Where it lives |
|---|---|
| Pages and blocks | Content in Postgres, with a version kept on every save. Take a copy of the whole site under **Settings > Tools** on the **Export** tab. |
| Menu and form | Site data, also in Postgres. The starter form keeps its messages under **Submissions**. |
| Colours and fonts | Site styles that the theme reads. Switching themes keeps your content. |
| Nothing to build | Each change went live when you saved it. There is no build step and no deploy. |
