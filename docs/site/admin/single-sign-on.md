---
title: Set up single sign-on
nav_title: Single sign-on
description: Let your team sign in to the admin with Microsoft Entra ID, Okta, Google Workspace or another OpenID Connect provider.
next: users-and-api-keys.md, roles-and-permissions.md, ../operate/outbound-connections.md
---

In this guide you connect the admin sign-in to an identity provider your organisation already uses, so people press a **Continue with** button instead of typing a Hatamoto password. At the end anyone with a verified email in a domain you allow can sign in, new people get the role you chose, and passwords keep working.

Single sign-on is part of Hatamoto, off by default, and uses OpenID Connect (OIDC). It covers one provider at a time; SAML, SCIM and group-to-role mapping are not supported, and single sign-on cannot be made the only way in.

## Before you start

- An owner account. Only owners see the single sign-on card, and saving it asks for your password again.
- The site address set under **Settings > General**, because the redirect URL you give the provider is built from it.
- Admin access to the identity provider: Microsoft Entra ID, Okta, Google Workspace or any other service with an OpenID Connect discovery document at `<issuer>/.well-known/openid-configuration` on a public address. A provider on a private network is refused.
- The email domains of the people who may sign in, for example `example.com`.

## Steps

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

::: steps
1. Open **Settings > Users > Sign-in** (`<admin>/settings/users/sign-in`) and find the card **Single sign-on (OIDC)**. Copy the address from the **Redirect URL** card on the same page.

2. Register Hatamoto at your provider, with that redirect URL as the allowed redirect, and note the issuer, client ID and client secret. The steps for Microsoft Entra ID, Okta and Google Workspace, with each provider's issuer address and the claim it must send, are in [SSO.md](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/SSO.md) in the repository.

3. Back in the card, turn on **Turn on single sign-on** and fill in the fields:

   | Field | What to enter |
   |---|---|
   | Provider name | The label on the sign-in button, which reads "Continue with" and this name. |
   | Issuer URL | The issuer from step 2, as `https://`, with no query or fragment. |
   | Client ID, Client secret | From the app you registered. The secret is stored sealed, is never shown again, and a blank field keeps the saved one. |
   | Allowed domains | The part after the `@` of permitted emails, comma separated. At least one is required. |
   | New users get | The role of an account created on first sign-in. Owner gives full control, so choose Editor or a smaller role unless you mean it. |
   | Link to existing accounts by verified email | Off by default. On, a verified email that matches an existing account in an allowed domain signs in to that account; an owner account is never linked. Leave it off for a provider that lets people choose any email address. |

4. Press **Save** and confirm your password.

5. Press **Test sign-in**. Hatamoto fetches the provider's discovery document and signing keys and reports "The provider answered and its signing keys loaded" or what failed. It sends no secret and signs nobody in, so it cannot tell you whether the client ID, secret or redirect URL are right.

6. Sign out, open the sign-in page in a private window and press the **Continue with** button. Sign in at the provider and come back.
:::

## Check it worked

You land in the admin, and **Settings > Users** lists the account that signed in, with the role you chose if it was created now. The audit log records every outcome of a single sign-on: signed in, asked for the second step, refused with a short reason, account created, or identity linked. A person who set up a passkey or an authenticator app on their Hatamoto account is still asked for it after single sign-on; the provider's own second factor is not trusted.

If the sign-in page comes back with "We could not sign you in with that provider", open the audit log: the entry carries the reason, such as `email_unverified`, `domain_not_allowed` or `account_exists`. If the provider itself refuses, check that the redirect URL you registered matches the one on the card exactly. `email_unverified` means the provider did not mark the email as verified; `domain_not_allowed` means its domain is not in **Allowed domains**; `account_exists` means a colleague already has a password account, so either turn on **Link to existing accounts by verified email** or let them keep using their password. Password sign-in is never switched off by this feature, so a wrong issuer cannot lock you out: sign in with your password and fix the card.

Changing the issuer later makes everyone a new identity: with the link switch on, existing accounts are linked again by email on the next sign-in, and with it off they are refused. People created by single sign-on have no password; before rolling back to a release older than v1.4.2, give them one with `hatamoto user reset-password` or remove them.
