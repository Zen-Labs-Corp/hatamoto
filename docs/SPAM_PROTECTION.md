# Spam protection

Every public form submission passes one spam pipeline on the server, whether it comes from the
JavaScript form or a plain browser post. Configure it once at **Forms > Spam protection**
(owners only). Each form then chooses whether it also needs the captcha.

## What runs, in order

1. **Honeypot.** A hidden field people leave empty. A filled field gets a fake success and nothing
   is stored. Each form can switch it off in its Settings (`honeypot_off`); it is on by default.
2. **Captcha.** Only for forms with **Require the spam check (captcha)** switched on, and only when
   a provider and a readable secret key are set. A missing or failed check answers 422 with "Please
   complete the spam check and try again." and nothing is stored. A provider outage counts as a
   failed check.
3. **Minimum time to submit.** A submission faster than the setting (default 3 seconds) trips a rule.
4. **Content rules.** More links than allowed (default 2), a blocked word (not case sensitive; entries match whole words, so `casino` does not block
   `casinos`, while an entry that starts or ends with punctuation such as `.ru` or `@mail.ru`
   matches inside longer text), or a
   blocked script such as Cyrillic trips a rule.
   A form can add its own word list in Settings. A match is always stored as Spam, even when the
   site action is refuse.
5. **Per-form rate limit.** A form can allow N submissions an hour per visitor (Settings, 0 or empty
   is no limit). The count comes from the stored IP; when the form does not keep IPs, an in-memory
   counter per process is used. An IPv6 sender is counted per /64 (its whole network prefix), and
   that count is also kept in memory per process, so a restart resets it. Over the limit is stored
   as spam with the reason "rate limit".

The minimum time and the content rules apply to every form, with or without the captcha.

**Forms with a file field.** The file limits (allowed extension, content check, size) are applied
while the request is read, before these checks run, and a refused file stops the submission. A
file is written to its final place only after the checks pass; a submission refused or dropped
by them leaves no file. A submission saved as Spam keeps its file, so you can review it, and the
file is deleted with that submission. The body is capped at the form's file limits plus a small
allowance, but a proxy or CDN in front has its own body-size limit (some default to 1 MB), so
raise it to at least the form's largest file (25 MB at most) for the form paths, or large
uploads fail before reaching Hatamoto.

The store of form files holds at most `FORM_UPLOAD_MAX_TOTAL_MB` megabytes in total (default 1024,
see the [configuration reference](site/operate/configuration-reference.md)). When it is full, a
file part is refused with a message on that field and the submission is not saved; space frees up
as submissions with files are deleted.

When a rule trips, **Save as Spam** (the default) stores the submission with the Spam status. The
visitor still sees the normal success message, but no notification email, confirmation email or
form hook fires. Find these in Submissions with the Spam filter, and change the status of any false positive.
**Refuse submission** answers 422 ("Your message could not be accepted.") and stores nothing.

## Providers

| Provider | Notes |
|---|---|
| Cloudflare Turnstile | Visible widget above the submit button. |
| Google reCAPTCHA v3 | Invisible. Scores below 0.5 fail. Version 2 (checkbox) is not supported. |
| hCaptcha | Visible widget above the submit button. |

Create a site in the provider's dashboard, paste the **site key** and **secret key** into the page,
and save. **Test connection** checks the keys as entered with the provider, before you save (a blank secret field tests the saved secret). Only the
chosen provider's addresses are added to the page's Content Security Policy, and only while a
provider is set.

The secret key is encrypted in the database with a key derived from `HATAMOTO_SECRET`. It is never
shown again, never written to the audit log and never sent to the browser. Leave the field blank
when saving to keep the stored key.

## Switch on, no keys

If a form requires the captcha but no provider keys are usable, submissions are accepted (the other
layers still run) and a warning appears on the form editor and on the Spam protection page. This
is deliberate: a misconfigured site keeps taking enquiries instead of silently dropping them.

## Preview site pins

A visitor's pin on a preview site (`POST /-/preview/pin`) runs `Check` with the subject `preview-pin`, over the name and the comment. A filled honeypot field (`website`), or a verdict of Spam or Refuse, answers 422 "Could not post, try again" and stores nothing. The page fetches the timing token with the pin list (`GET /-/preview/pins`) and posts it back, so the minimum-time rule applies without a token in cached HTML. No captcha is asked for.

Two rate limits apply: the shared `/preview/` limit, and a limit for pin posts of 5 per address with a refill of one every 5 seconds. A preview site holds at most 200 open pins; the 201st answers 409 until some are resolved.

## Operating notes

- **Rotating `HATAMOTO_SECRET`** makes the saved captcha secret unreadable. The site then behaves as
  if no keys were set and the page asks you to enter the secret key again. Nothing else breaks.
- **Page cache.** Saving the page purges the page cache, so the widget and site key appear at once.
  A CDN or browser that caches pages itself can serve the old Content Security Policy for up to
  5 minutes. A cached page from before the captcha was switched on has no widget, so the form is
  refused. The page reloads itself once to fetch the current version, keeping what the visitor
  typed (and the original timing token) in the tab's sessionStorage; if the form is still
  refused after that, the visitor sees the message and can reload by hand once the cache expires.
- **Timing token.** The page fetches a signed token when it loads, so cached HTML never contains
  one. A post without a token (JavaScript off, or a bot that skips it) skips only the minimum time
  check. The captcha and the content rules still apply, and a captcha form refuses it.
- **Replays.** The token is not single use. The per-IP submit rate limit covers this.
- **Without JavaScript** a captcha form cannot be submitted, because the check needs a script.
  Forms without the switch still work.

## Edge advice

This feature stops spam at the application. It does not replace edge protection. If you run behind
Cloudflare or another WAF, also turn on its bot and rate limiting rules for `POST /forms/*` and
`POST /api/v1/public/forms/*`. These settings are not managed by Hatamoto.

## Static mode

With static hosting on (see [STATIC_EXPORT.md](STATIC_EXPORT.md)), the forms on the static site post to the live origin, for example a site at `https://static.example.net` whose forms post to `https://live.example.net`.

- A post whose `Origin` is the static origin must carry a valid timing token. This is the same rule as for sandboxed pages that send `Origin: null`.
- A visitor without JavaScript on the static site therefore cannot submit a form, because no token is fetched. Link them to the standalone `/f/<slug>` form page on the live origin.
- A post from any other site is refused: `403` for the JavaScript route, a `303` redirect with `?form_error=1` for the no-JavaScript route. Nothing is stored.
- Rate limits are per client address and apply unchanged.
- The timing token lives 24 hours, so a tab left open longer has its token refused and the visitor has to reload the page.
- Behind a CDN or proxy, set the trusted proxies so that the limits and the comment tokens see the real client address, not the proxy's.
