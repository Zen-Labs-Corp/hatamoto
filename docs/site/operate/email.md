---
title: Set up email
nav_title: Email
description: Connect Hatamoto to an SMTP server so password resets, invitations and form notifications reach people, then send a test message.
next: configuration-reference.md, ../admin/users-and-api-keys.md
---

In this guide you connect Hatamoto to an SMTP server and send a test message. Hatamoto sends a small amount of mail: password resets, user invitations, form notifications and form confirmations. An owner sets email up in the admin, at **Settings > Email**. You can also supply it in the server's environment instead; settings saved in the admin win.

## Before you start

- An account with the owner role, the role that can change settings, in the admin.
- An SMTP account and its user name and password. Note which port and security the provider asks for: usually port 587 with STARTTLS, or 465 with TLS (SSL).
- A sender address on your own domain, with SPF, DKIM and DMARC records for that provider.
- `PUBLIC_BASE_URL` set, or the Site address setting filled in, because reset and invitation links are only mailed when one of them is set.

## Steps

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

1. Sign in as an owner and open **Settings > Email** (`<admin>/settings/email`). The first-run wizard shows the same form, so it may be filled in already.

2. Choose a **Provider**. Every provider except **Custom** fills in the host for you; for **Amazon SES**, pick the **Amazon SES region** (it starts as `us-east-1`). For a service that is not listed, choose **Custom** and enter its **Host**. The service presets and what each one expects as the user name and password:

   | Provider | Host | Username | Password |
   |---|---|---|---|
   | Brevo | `smtp-relay.brevo.com` | the SMTP login under SMTP & API | an SMTP key (not an API key) |
   | Elastic Email | `smtp.elasticemail.com` | the SMTP credential's user name | the SMTP credential's password |
   | Mailgun (US) / Mailgun (EU) | `smtp.mailgun.org` / `smtp.eu.mailgun.org` | the SMTP user name from your account | its password |
   | MailerSend | `smtp.mailersend.net` | the SMTP user generated for the domain | its password |
   | Mailjet | `in-v3.mailjet.com` | the API key | the secret key |
   | Postmark | `smtp.postmarkapp.com` | the Server API token | the same Server API token |
   | SendGrid | `smtp.sendgrid.net` | the word `apikey` | an API key with Mail permission |
   | SendLayer | `smtp.sendlayer.net` | the user name under SMTP Credentials | its password |
   | SMTP.com | `send.smtp.com` | the SMTP user name from your account | its password |
   | SMTP2GO | `mail.smtp2go.com` | an SMTP user from Sending > SMTP Users | its password |
   | SparkPost (US) / SparkPost (EU) | `smtp.sparkpostmail.com` / `smtp.eu.sparkpostmail.com` | `SMTP_Injection` | an API key with Send via SMTP |

   Postmark sends through your default transactional stream. Microsoft 365 is not a preset: Microsoft turns off password sign-in for SMTP by default at the end of 2026, so use a service from the list instead. For any other provider choose **Custom** and enter its **Host**. Use the provider's host name, not an IP address, because the certificate is checked against that name.

3. Set **Port** and **Security** to what the provider asks for. **STARTTLS** usually goes with port 587, and **TLS (SSL)** with port 465. **None** sends without encryption. It is allowed for `localhost`, `127.0.0.1` or `::1`, or for a host on a private network (Docker, LAN, Tailscale) when **Username** and **Password** are left blank. See [Test with a mail catcher](#test-with-a-mail-catcher).

4. Enter the **Username** and **Password**, or leave both blank if the server needs no sign-in. If you later change the host or the user name, enter the password again: a blank password keeps the saved one only while those two stay the same.

5. Enter the **From address** and, optionally, a **From name**. A blank From name uses your site name, and follows it when you rename the site.

6. Select **Save**. Hatamoto first checks that it can connect and sign in, without sending mail. If a step fails, the page shows the error and nothing is saved. It applies at once.

7. Select **Send a test email** to send a message to your own address.

### Use the environment instead

To keep mail settings in the server's environment, leave **Settings > Email** empty and add the `SMTP_*` variables: under systemd in `/opt/hatamoto/config/hatamoto.env`, under Docker in the `environment:` block of the `hatamoto` service, written as `KEY: value`. These variables use STARTTLS unless `SMTP_SECURITY` says `tls` or `none`, so a port such as 465 needs `SMTP_SECURITY=tls` or the admin form. Quote a value that has spaces, as below: the file is also loaded by bash for the `hatamoto` commands, and systemd removes the quotes.

```ini
SMTP_HOST=smtp.example.com
SMTP_PORT=587
SMTP_USERNAME=hatamoto
SMTP_PASSWORD=app-specific-password
SMTP_FROM=noreply@example.com
SMTP_FROM_NAME="Example Site"
```

Set `SMTP_FROM` whenever `SMTP_HOST` is a real host: Hatamoto refuses to start with the default `noreply@localhost`. Then restart the service (`sudo systemctl restart hatamoto-api`), or under Docker run `docker compose -f docker-compose.yml -f production.yml up -d`, which recreates the container with the new environment.

Settings saved in the admin replace these variables as a whole, not field by field. **Use the server's SMTP_* settings instead** on **Settings > Email** deletes the saved settings and goes back to the environment.

While email is off, Hatamoto still works: owners get one-time links to pass on, and form submissions are kept in the admin without a notification. The full list of mails, these fallbacks and the rules for several processes are in the [configuration reference](configuration-reference.md#email-delivery).

### Test with a mail catcher

A mail catcher accepts every message and shows it in a web page instead of delivering it, so you can test email without a real account. It speaks plain SMTP, so you use Security **None**.

Under Docker, the `mailpit` service in `docker-compose.yml` is a catcher that does not start by default. Start it with:

```bash
docker compose --profile mail up -d
```

Then in **Settings > Email** choose **Custom**, set **Host** to `mailpit`, **Port** to `1025` and **Security** to **None**, and leave **Username** and **Password** blank. Send a test email and read it in the catcher's web page at `http://localhost:8025`. The web page listens on the server's own address only, because it shows every message, reset links included, without a sign-in. On a remote server open it through an SSH tunnel (`ssh -L 8025:localhost:8025 you@your-server`), then browse to `http://localhost:8025` on your own machine. Port 1025 is not published on the host: only the `hatamoto` container reaches it.

To use the environment instead, add this to the `environment:` block of the `hatamoto` service (under systemd, write the same names as `KEY=value` lines in `hatamoto.env`) and restart:

```yaml
SMTP_HOST: mailpit
SMTP_PORT: "1025"
SMTP_SECURITY: none
SMTP_FROM: site@example.test
```

A catcher on your LAN or on a Tailscale network works the same way. Use its host name or address as **Host**. Security None connects only to loopback (`localhost`, `127.0.0.1`, `::1`) and to private addresses: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10` (Tailscale), `fc00::/7` and link-local addresses. A host name is checked when Hatamoto connects: if it resolves to a public address, the connection is refused and the page names that address.

Two rules keep this safe:

- With a user name or password, None works only for `localhost`, `127.0.0.1` or `::1`. Credentials are never sent unencrypted to another host. For a catcher on a private network, leave both blank.
- None is unencrypted. Anyone on the network path can read the mail, so use it for testing and for trusted networks only. For a real provider, use STARTTLS or TLS (SSL).

On **Settings > Email** the status line reads "Email sends unencrypted to mailpit on your private network." while None is saved for a host that is not loopback.

## The email log

Every email Hatamoto sends, or drops, leaves one entry in **Settings > Email log** (`<admin>/settings/email/log`, owners only). Each entry has the time, the recipients, the subject, the kind and a status:

- **Sent**: the mail server accepted it. This is not proof it was delivered; bounces and opens are not tracked.
- **Failed**: the mail server refused it. The entry shows a short error with any SMTP user name and password removed. Nothing is retried; fix the cause and resend.
- **Suppressed**: email is not set up, or `EMAIL_DISABLED` is `true`, so nothing left the server.

Use the **Status** filter to see one status at a time. The kind says why the mail was sent: form notification, form forward, form confirmation, password reset, invitation, admin address mails, test email, run digest, or `Plugin: <id>` for a mail a plugin sent with `mail.send`.

Open an entry to read it. **Resend** sends the stored message again to the same recipients and adds a new entry that links back to the original. Password reset, invitation and the two admin address mails carry a private link, so their body is never stored: the entry says "Body not stored" and has no Resend. Form notifications, forwards and confirmations hold what a visitor typed, so their body is never stored either, and the entry says so. A form confirmation keeps only a masked address (`a***@e***.com`), because it goes to an address the visitor typed. A form notification and the digest of automatic updates keep only a masked address too, because they go to the owner's own address. A mail with a masked address has no Resend. A form notification whose subject is built from `{{field}}` tokens is logged with the tokens unfilled. A plugin that sends a mail with `private` leaves an entry with no body and masked addresses, and the entry says the plugin marked it private. A plugin mail sent without `private` keeps its body, but in every http or https link only the host stays and the rest is shown as `[hidden link]` (for example `https://example.org/[hidden link]`), because a link often carries a secret. Only an entry where something was hidden says so and has no Resend. Send mail that carries a secret with `private`. Entries stored before this change keep their bodies until the 30-day retention removes them. None of the entries described here has Resend. For the other kinds the page says "Body no longer kept" once the body period has passed.

What the log keeps:

| Mail | Body | Recipients | Subject |
|---|---|---|---|
| Plugin mail sent with `private` | never | masked | as sent |
| Plugin mail sent without `private` | **Keep message bodies** days, links shown as host plus `[hidden link]` | as sent | as sent |
| Form notification | never | masked | the default, or your template with the `{{tokens}}` unfilled |
| Form forward | never | the address an admin typed | "Fwd: Form Submission ..." |
| Automatic updates digest | **Keep message bodies** days | masked | as sent |
| Form confirmation | never | masked | the subject you set |
| Other mail | **Keep message bodies** days | as sent, unless the kind masks them | as sent |

Every entry is kept for **Keep log entries** days. A plugin that does not send `private` keeps its body, with bearer links hidden, for the body period, so ask the plugin's author to keep personal data out of the subject and to mark mail that carries what a visitor sent. Entries written before this change are cleaned by the first daily purge after the upgrade: form bodies are cleared and confirmation, form notification and digest addresses are masked. Plugin mails logged before the upgrade keep their links until the body period ends, then age out with the entry period.

Under **Settings > Email**, **Keep message bodies (days)** (default 30) and **Keep log entries (days)** (default 90) set how long the text and the entry live. Each is 1 to 365 days and bodies cannot be kept longer than entries. Form mails never keep a body, so these periods apply to the other kinds.

## Check it worked

**Settings > Email** shows **Email is set up**, and a **Using:** line says where the settings come from: "settings saved here" or "the server's SMTP_* settings". The test says `Test email sent to <your address>. Check your inbox.`, and the message arrives from the name and address you set. A second check: sign out, use **Forgot your password?** on the sign-in page with your own address, and follow the link in the mail within one hour.

If the page asks you to "Re-enter your SMTP password", the server secret has changed: enter it again. Until then Hatamoto uses the server's `SMTP_*` settings.

If the test says `The test email could not be sent`, or nothing arrives:

1. Search the log for `failed to dial SMTP server` (the host or port cannot be reached), `failed to start TLS` (the server does not offer it, or its certificate does not match the host) or an authentication error.
2. Check that the server reaches the provider's port:

   ```bash
   openssl s_client -starttls smtp -connect smtp.example.com:587
   ```

3. Check that the sender's domain has SPF, DKIM and DMARC records for the provider.
4. Make sure `EMAIL_DISABLED` is not `true`. It switches off every send, even with saved settings; the log shows `email disabled by EMAIL_DISABLED env var, dropping send`. **Settings > Email** warns that email is switched off, but invitations and forms still report success.

If a user is locked out while you fix email, set a password from the shell on the server, as the service user:

```bash
hatamoto user reset-password --email you@example.com
```

It prints a temporary password (unless you pass one with `--password-stdin`), unlocks the account and signs the user out everywhere. See the [command-line reference](cli-reference.md).
