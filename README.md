# Praeco

A self-hosted, configurable WhatsApp group bot written in Go with [whatsmeow](https://github.com/tulir/whatsmeow). It relays announcements from a GitHub Markdown file and maintains an auditable moderation register in a separate private repository. Group names, identifiers, repositories and credentials are deployment settings, not source code.

## Features

- Watches one configured GitHub repository, branch and Markdown file; no website scraping.
- Announces new entries to one configured WhatsApp group, with a link to the source.
- Persists announcement checkpoints and a retry queue in SQLite, so normal restarts do not resend existing entries.
- Checks live WhatsApp group membership and administrator status before accepting moderation commands.
- Stores warnings and revocations in a private GitHub repository with a readable active-warning mural.
- Uses unique warning IDs, message-based deduplication, preserved revocation history and non-forced Git commits.

## Getting started

You need Docker with the Compose plugin, a WhatsApp account in the target group (preferably a dedicated account), a GitHub repository containing the announcement file, and a separate **private** GitHub repository with an initialized branch.

Create a fine-grained GitHub token restricted to the private administrative repository with **Contents: read and write** permission. GitHub also grants metadata access. A public monitor repository can be read anonymously; for a private monitor or greater rate-limit headroom, supply a separate read-only token restricted to it.

```bash
git clone https://github.com/justdavinci/praeco-bot.git
cd praeco-bot
cp .env.example .env
chmod 600 .env
```

Edit `.env` with the following deployment-specific values:

| Variable | Purpose |
| --- | --- |
| `PRAECO_NAME` | Name used in bot messages |
| `PRAECO_GROUP_JID` | Target group JID (obtain after pairing) |
| `PRAECO_MONITOR_REPO` | Source repository in owner/name format |
| `PRAECO_MONITOR_BRANCH` | Source branch, default main |
| `PRAECO_MONITOR_PATH` | Source Markdown file, default ATUALIZACOES.md |
| `PRAECO_MONITOR_TOKEN` | Optional read-only token |
| `PRAECO_ADMIN_REPO` | Separate private administration repository |
| `PRAECO_ADMIN_BRANCH` | Administration branch, default main |
| `PRAECO_ADMIN_TOKEN` | Required private-repository write token |
| `PRAECO_MAX_WARNINGS` | Maximum active warnings per member, default 3 |
| `PRAECO_TIMEZONE` | Display timezone, default America/Sao_Paulo |
| `PRAECO_POLL_INTERVAL` | Check interval, default 120s (minimum 30s) |
| `PRAECO_ANNOUNCE_EXISTING` | Announce the first snapshot, default false |
| `PRAECO_ANNOUNCE_EDITS` | Announce edits to known entries, default false |

Only after setting the desired repository credentials, build the image and pair in a private interactive terminal:

```bash
docker compose build
docker compose run --rm -it praeco pair
docker compose run --rm -it praeco groups
```

In WhatsApp, open **Linked devices > Link a device** and scan the QR code during pairing. Copy the desired group's JID from the second command into `PRAECO_GROUP_JID` in `.env`. The account must be a group member and have permission to send messages.

```bash
docker compose up -d
docker compose logs -f praeco
```

Use `docker compose down` to stop the service. Keep the named data volume: it contains the WhatsApp session and the persistent announcement state. Do not use `down -v` for routine updates. Use one running instance for each configured group/session; distributed deployment is not supported.

### Local development

Go 1.26 or newer and a C compiler are required for the SQLite driver.

```bash
go mod download
go test ./...
go vet ./...
go build -o bin/praeco ./cmd/praeco
set -a
. ./.env
set +a
./bin/praeco pair
./bin/praeco groups
./bin/praeco run
```

Update and reload the environment with the group JID before `run`. The default local data directory is `./data`.

## Commands

Command names and responses are in Portuguese/Latin.

| Command | Permission | Operation |
| --- | --- | --- |
| `!$actiones` | Any group member | Show commands |
| `!$monitiones` | Any group member | List current warnings for group members |
| `!$advertere @membro motivo` | Group administrator | Issue a warning using a real WhatsApp mention |
| `!$no-advertere M-ID [motivo]` | Group administrator | Revoke a specific warning by its complete ID |

Example: send `!$advertere @membro Desrespeito às regras do grupo`, selecting the member from the WhatsApp mention picker rather than typing a name. The bot confirms the target, reason, date, active count and warning ID. To revoke it, copy that ID from the active register and use `!$no-advertere` followed by the ID and an optional reason.

Administrator status is taken from WhatsApp, not a hard-coded allowlist. The default three-warning limit does not automatically ban anyone. Revocation removes the warning from the active mural but preserves the original record and the revocation event. There is no automatic expiration. Commands from other groups, private chats, stale messages, edits and the bot's own account are ignored.

## Announcement format

The monitored Markdown file supports dated sections with individual announcement headings or flat second-level headings:

```markdown
# Updates

## 28 de dezembro de 2026

### New library material
<!-- praeco:id=library-2026-12-28 -->

A new document is available in the repository.
```

The optional unique marker gives the entry a stable identity even if its heading changes. Without it, the identity is based on the date and title. When adding/editing entries, retain existing headings and IDs; duplicate identities are rejected. The first run records a baseline rather than flooding the group with old announcements. Later new entries are queued for delivery. Edited known entries are silent by default; opt in with the corresponding configuration variable. Removing entries does not issue a notification.

## Administrative register

Initialize the private repository's configured branch with an initial commit (for example, a README). The bot creates the register if it does not already exist upon the first successful warning:

- `ADVERTENCIAS.json`: canonical versioned record, including warning IDs, issuer, target, reason, date and optional revocation.
- `ADVERTENCIAS.md`: generated view of active warnings, including the date in UTC.

Both files are updated in a single Git commit. Do not edit the generated mural manually or delete historical records. The bot refuses to write to a public administration repository. GitHub timestamps, revisions and history supplement the application-level audit trail, but administrators with repository write access can still modify it; it is not a tamper-proof audit log.

## Security, privacy and operational limits

- Never commit `.env`, the private ledger, QR codes or SQLite session files. Keep the data volume and backups access-controlled; the session is sensitive and not encrypted by Praeco itself.
- The register avoids raw WhatsApp JIDs by storing deterministic hashes of verified identity aliases. These are pseudonyms, not anonymous data; names and reasons may still identify members. Keep the administrative repository private, obtain appropriate member consent, avoid sensitive reasons, and set suitable data-access and retention policies.
- The bot checks GitHub and WhatsApp permissions before moderation changes. Use an account other than the bot's linked account to issue commands.
- GitHub writes are deduplicated by command event and checked for concurrent updates. If a write succeeded but the WhatsApp message failed, consult the mural before issuing another command.
- Announcements use a persistent retry queue and stable outgoing message IDs. Delivery is best-effort/at-least-once; an interrupted send may produce duplicate delivery, and changing/removing the state volume can lose checkpoints. Commands received while the service is offline are not guaranteed to be processed.
- If logged out, stop the service, protect a backup and remove only the invalid session database (not the announcement-state database) before pairing again.
- Whatsmeow is an unofficial WhatsApp Web client; compatibility and account availability are not guaranteed. Use only with permission in groups you administer, respect WhatsApp's applicable terms, and avoid unsolicited or high-volume messages.

## Tests and license

The unit/integration tests use simulated GitHub/WhatsApp interfaces and local SQLite, not live WhatsApp accounts. GitHub Actions is configured for verification, vet, race tests and compilation.

MIT license. Whatsmeow is a separate dependency with its own license.
