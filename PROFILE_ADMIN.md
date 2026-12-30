# Profile administration

This server-side endpoint is enabled only for the explicit allowlist in the hash-only deployment configuration or server environment. It does not expose SQL, sessions, keys, message bodies, contact lists, private media or the contents of the bio.

To activate for explicitly approved profiles, provision a 32-byte cryptographically random secret through the hosting platform's secret manager. Encode as unpadded base64url (43 characters). Put the hex SHA-256 digest of that **encoded token** in the server-only environment variable `YECHAT_PROFILE_ADMIN_SHA256`. Keep the actual token in a password manager; do not put it in source, URLs, APKs, logs, or chats.

For automatic deployments from GitHub, `profile-admin-access.json` embeds only the SHA-256 digest and explicit allowlist of public IDs. Never commit the secret itself. The owner has approved CNS52 as the initial scope. If server environment variables are present, they take precedence, including empty values (which disable access). Rotate the digest or replace it with an empty value and redeploy to revoke. Treat profile privacy preferences as sensitive. Enable further IDs only after explicit authorization.

- `GET /admin/v1/profiles/{id}`: approved public ID, nickname and privacy settings.
- `PATCH /admin/v1/profiles/{id}`: nickname and privacy settings; can restrict existing visibility but cannot expand it or enable previously disabled incoming chats. Users change broader visibility through their own authenticated settings.

Send the token in the Authorization header as Bearer, and a short `X-Admin-Reason` header for every successful operation. Requests are rate limited. Every successful read and change is recorded with public ID, timestamp, operation, reason and changed field names. Profile writes and the audit record commit atomically. No message content is returned or modified. The endpoint does not change the existing Android app or its routes.
