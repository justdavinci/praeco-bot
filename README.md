# Praeco

A self-hosted, configurable WhatsApp group bot written in Go with [whatsmeow](https://github.com/tulir/whatsmeow). It relays announcements from a GitHub Markdown file and maintains an auditable moderation register in a separate private repository. Group names, identifiers, repositories and credentials are deployment settings, not source code.

## Features

- Watches configured Markdown files in the public monitoring repository and the private administrative repository; no website scraping.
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

Use `docker compose down` to stop the service. Keep the named data volume: it contains the WhatsApp session and the persistent announcement state. Do not use `down -v` for routine updates. Use one running instance per WhatsApp session (including both main and Certamen groups); distributed deployment is not supported.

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

Command names and responses are in Portuguese/Latin. Public help groups commands by purpose and is generated from the group command inventory. The dedicated Certamen help lists only its own commands. The Monarca's appointment/removal commands and private secretariat/emergency controls remain unlisted in public help.

| Command | Permission | Operation |
| --- | --- | --- |
| `!$actiones` | Any group member | Show commands |
| `!$monitiones` | Any group member | List current warnings for group members |
| `!$hierarchia` | Any group member | Show the institutional hierarchy |
| `!$calendarium` | Any main group member | Upcoming institutional activities |
| `!$agenda` | Any main group member | Today's remaining activities |
| `!$proxima` | Any main group member | Next activity |
| `!$scriptura` | Any main group member | Guide to biblical books and verse lookup |
| `!$verbum Jo 3,16` | Any main group member | Look up a Bible verse or range |
| `!$advertere @membro motivo` | Group administrator | Issue a warning using a real WhatsApp mention |
| `!$no-advertere M-ID [motivo]` | Group administrator | Revoke a specific warning by its complete ID |

Example: send `!$advertere @membro Desrespeito às regras do grupo`, selecting the member from the WhatsApp mention picker rather than typing a name. The bot confirms the target, reason, date, active count and warning ID. To revoke it, copy that ID from the active register and use `!$no-advertere` followed by the ID and an optional reason.

Administrator status is taken from WhatsApp, not a hard-coded allowlist. The default three-warning limit does not automatically ban anyone. Revocation removes the warning from the active mural but preserves the original record and the revocation event. There is no automatic expiration. Moderation commands from other groups and private chats are ignored. The separate private secretariat is described below. Stale messages, edits and the bot's own account are ignored.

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

## Institutional schedule and direct-message secretariat

The public monitoring repository may contain `CALENDARIO.md`. The separate private administrative repository contains `AVISOS.md` and `GOVERNANCA.json` in addition to the warning register. Paths are configurable with `PRAECO_CALENDAR_PATH`, `PRAECO_NOTICES_PATH` and `PRAECO_GOVERNANCE_PATH`; these defaults also apply to existing deployments without editing their environment.

### Private commands

Send commands to the **bot account's personal chat** from a different WhatsApp account. The bot checks current membership and group administrator status for each secretariat command. Ordinary group members cannot access administrative notices, even if they discover command names. These commands are not advertised in the group's `!$actiones` list.

| Private command | Purpose |
| --- | --- |
| `!$secretarium` | Private administration help |
| `!$notifica [@all] title \| text` | Send a notice immediately |
| `!$praenuntia [@all] YYYY-MM-DD HH:MM \| title \| text` | Schedule a notice |
| `!$notitiae` | List recent private notices and local delivery state |
| `!$revoca-notitiam ID` | Cancel a not-yet-delivered notice |
| `!$differ ID \| YYYY-MM-DD HH:MM` | Reschedule a not-yet-delivered notice |
| `!$identitas` | Return your own verified WhatsApp aliases in private (any current group member) |

Examples, using the configured local timezone:

```text
!$notifica @all Leitura | A reunião começa em dez minutos.
!$praenuntia @all 2027-01-03 18:00 | Reunião | A atividade começará às 20h.
!$differ N-EXAMPLE | 2027-01-04 18:00
!$revoca-notitiam N-EXAMPLE
```

The optional literal `@all` instructs the bot to mention current group members using actual WhatsApp mention metadata (not individual private messages). A five-minute cooldown limits collective mentions; other notices within that interval still send without mentions. Large groups may receive additional mention-only messages in batches; notification delivery depends on WhatsApp/client settings. A private confirmation means the notice was **registered** in GitHub, not yet sent. Once a notice is sent, its ID cannot be used to send it again. Use a new notice to publish a follow-up.

The private register can also be edited directly; keep its format and unique stable IDs:

```markdown
## Reunião

- ID: meeting-001
- Criado: 2027-01-02T12:00:00-03:00
- Envio: 2027-01-03T18:00:00-03:00
- Mencionar todos: sim
- Estado: ativo

A reunião começará às 20h.
```

`Envio: imediato` means the entry is due at its required creation timestamp. To cancel, set `Estado: cancelado`. The file is a managed register: it is normalized when the bot writes it. Do not add arbitrary level-two sections, duplicate IDs, or unsupported metadata fields. Preserve history. The bot refreshes current private notices before delivery and checks for due work approximately every ten seconds; private DM creation wakes the poll immediately. Direct GitHub edits are picked up on the configurable polling interval.

### Calendar (public source)

Place entries in `CALENDARIO.md` like this:

```markdown
## Leitura coletiva

- ID: reading-2027-01-03
- Data: 2027-01-03
- Horário: 20:00
- Duração: 60 minutos
- Local: Google Meet
- Lembretes: 24h, 1h, 10min
- Mencionar todos: sim
- Estado: ativo

Leitura e discussão do texto selecionado.
```

Reminders are relative to the event start. Use `0m` for a notice at the start. Omitting reminders lists the event without automatic reminders. Cancel by setting `Estado: cancelado`; reschedule by editing the date/time while preserving the activity ID. The public calendar is refreshed every three minutes or the configured poll interval, whichever is longer, to conserve anonymous API requests. A separate read-only monitor token is recommended for frequent polling. Commands available to current group members: `!$calendarium` (up to 20 future activities), `!$agenda` (today's remaining activities), `!$proxima` (next activity). All three commands are listed in the institutional section of the main group's public help.

The persisted delivery records share the SQLite state volume with announcement checkpoints. Due notices are retried for at most 15 minutes, and late pre-event reminders are never sent after the event starts. Repository fetch or parsing failures stop that source's new deliveries until it becomes readable again. Changes made just before a deadline may not be picked up until the next poll. A message already accepted for sending cannot be recalled by cancellation. As with announcements, delivery is best-effort, not exactly-once; keep the state volume across updates.

### Governance and monarch protection

The private governance file can be initialized with the following structure. Use only real, verified identities; this is an example, not a preassigned hierarchy.

```json
{
  "version": 1,
  "monarca": "member-001",
  "administradores": ["member-002"],
  "diretor": "",
  "conselho_editorial": [],
  "organizadores": [],
  "membros": {
    "member-001": {
      "nome": "Monarch's display name",
      "whatsapp_ids": ["REPLACE_WITH_VERIFIED_WHATSAPP_ID"]
    },
    "member-002": {
      "nome": "Administrator's display name",
      "whatsapp_ids": []
    }
  }
}
```

The monarch must use a verified WhatsApp identity. Send `!$identitas` in the bot's private chat from the monarch's account to obtain the aliases; put the returned values in `whatsapp_ids`. All role references must point to entries in `membros`. For other roles the display names suffice unless identity mapping is wanted. A vacant director or empty councils are allowed.

Do not commit this file to the public code repository. `!$hierarchia` displays only roles and names to group members; identifiers stay private. The bot authorizes warning issuance using WhatsApp administrator status as before, additionally reads governance at the exact administrative commit it will modify, and checks the monarch against live participant aliases. Missing, invalid, ambiguous or unresolvable monarch identity **blocks all new warnings** until corrected; revocations remain available. A concurrent change to the administrative branch triggers a fresh governance check. A valid monarch cannot receive ordinary warnings, including from administrators. Existing warning history is not rewritten. The monarch's designation is made by editing the private repository, never from group/DM commands; the current monarch may manage other offices through the appointment commands described below. Role assignments do not grant WhatsApp-administrator privileges.

### Updating an existing deployment

```bash
git pull
docker compose up -d --build
```

Keep the same project directory, `.env` and named data volume. No additional token is needed if the existing administration token has read/write access to the private repository. Set the monarch in governance immediately after upgrading; until then the warning safeguard is fail-closed. Do not remove the SQLite volume or re-pair merely to update the program. Deploy the updated bot before introducing the new `organizadores` field or term decisions: older bot versions cannot validate the new roles or strictly rewrite the expanded schema. The new roster reader accepts old files without the field, and the field is added automatically when the first organizer is appointed.

### Royal appointment, formalization, renewal and removal commands

Once the monarch's WhatsApp aliases are configured, the **current monarch alone** may appoint and remove institutional officeholders in the configured group. Select an actual WhatsApp mention; typing a member's name is insufficient. These commands are intentionally not included in public help.

```text
!$nomina @membro administrator
!$nomina @membro director
!$nomina @membro editor
!$nomina @membro editor | Nome público
!$nomina @membro organizador
!$formaliza @membro editor 30/12/2026
!$formaliza @membro organizer [DD/MM/AAAA]
!$renova @membro editor
!$renova @membro organizer
!$amove @membro administrator
!$amove @membro director
!$amove @membro editor
!$amove @membro organizador
```

The canonical roles are `administrator` (administration), `director` (single director), `editor` (editorial council), and `organizer` (organizers). Portuguese aliases are accepted. The optional display name on an appointment is useful if WhatsApp does not provide a suitable contact name. The bot links the selected member's verified aliases to their existing roster entry or creates a new entry automatically; manually created records with empty aliases must first be linked by editing the private JSON (never guessed by display name). One member can hold multiple distinct roles. Exoneração removes only the selected office, preserving other offices and the member record. An occupied director office must be expressly vacated before appointing another director.

Only `editor` and `organizer` have three-calendar-month terms. Use `!$nomina` for a new appointment only after receipt of the signed acceptance; it begins on the institutional date of the act. For a holder already appointed without a recorded term, use `!$formaliza @membro editor|organizer [DD/MM/AAAA]` after receipt of the signed term. Omit the date to use today; a documented past effective date cannot precede the existing appointment or occur in the future. The original appointment is retained, and formalization is a distinct act. After the term ends, use `!$renova` only after administrative approval and a fresh signed acceptance. No renewal or disciplinary sanction occurs automatically. The hierarchy marks a term as ended on its end date. Calendar-month arithmetic clamps to the last valid day of shorter months. Do not infer a term for legacy appointments.

Each successful change appends a decision with the role, monarch, target, timestamp, hashed command event and applicable term dates to the private `historico_nomeacoes` array in `GOVERNANCA.json`. The bot posts a named, mentioned institutional act after confirming the Git commit. Replayed commands cannot reapply decisions, even after a later removal. The exact current governance snapshot and live group identities are checked on every attempt, including branch conflicts; an unconfigured or ambiguous monarch cannot mutate the roster. If a confirmation message fails to send, consult the hierarchy and the private history before repeating.

Appointments and removals change institutional offices only. They **do not grant or revoke native WhatsApp administrator status**. The monarch's own designation or succession is not editable through these commands; it must be managed in the private governance file.

### Public governance documents

To enable public publication, create a separate fine-grained GitHub token scoped to the **monitored public repository** with Contents: read and write (and the implicit metadata permission). Set `PRAECO_PUBLIC_TOKEN` in the deployment's private `.env`. Do not grant this token access to the private administrative repository. The monitoring token remains optional and read-only; administrative credentials are never reused for public writes. Without the new token, existing deployments continue working but publication is disabled.

The bot generates `HIERARQUIA.md` (current role holders) and `HISTORICO_NOMEACOES.md` (recorded appointments, formalizations, renewals and removals, including institutional display names, role, dates of term when applicable, and monarch) in the monitored repository and branch. Override the paths with `PRAECO_PUBLIC_HIERARCHY_PATH` and `PRAECO_PUBLIC_HISTORY_PATH` only if desired. These are generated files, not inputs; keep them distinct from the calendar and changelog. Confirm that the institutional names and historical entries are appropriate for public disclosure before enabling. Raw WhatsApp identifiers, member keys, event hashes, warnings and the private file itself are never copied into these files.

Every successful appointment, formalization, renewal or removal requests an immediate synchronization. A background reconciliation also runs at startup and the configured polling interval, so manual changes to the authorized private governance file and failed pushes are recovered. Both public documents are updated together in a single non-forced Git commit, only if the contents changed. The private governance remains authoritative: separate repositories cannot be updated atomically together, so public documents may be briefly outdated when an API call, token or branch protection prevents publication. Public-sync failures are logged and retried; they do not undo an already-recorded appointment. Existing public documents are replaced by the canonical projection, and historical decisions are not fabricated before the private decision log began. Ordinary previous revisions remain in Git history. The bot writes no website files and does not alter `ATUALIZACOES.md` for these publications.

### Scripture lookup

Every current group member may use `!$scriptura` (also listed in `!$actiones`) to display all 73 Catholic biblical books, their Portuguese abbreviations and chapter counts, along with verse lookup instructions. The lookup command is `!$verbum`, also listed directly in public help:

```text
!$verbum jo 3,16
!$verbum JO 3:16
!$verbum João 3,16-18
!$verbum 1 Coríntios 13,4
!$verbum Jó 1,1
```

Names and abbreviations are case-insensitive, including those containing accents. `Jo` refers to John's Gospel, while `Jó` or `Job` refers to the book of Job. The chapter and verse are required; ranges may contain up to ten verses. Numbering follows this Vulgate edition (e.g., some Psalm numbers differ from modern translations). The 73-book catalog uses Emendatio's API identifiers, including the extended Catholic books Esther and Daniel.

The source is [Emendatio](https://emendatio.reverdin.eu/pt/bibles/pt-figueiredo-1791/), António Pereira de Figueiredo's historical Portuguese translation, catalogued as CC0. The bot fetches only the requested chapter, selects the requested verse(s), preserves the text's original spelling, adds the reference and source, and caches up to 128 chapters for 24 hours. No token is needed. Invalid references, merged/empty verses and unavailable API responses are handled without fabricating text. The lookup never modifies any repository.

## Delivery safeguards and emergency controls

Praeco uses the unofficial whatsmeow client. WhatsApp may restrict or terminate an account
for unauthorized clients or automation regardless of these safeguards. Nothing here
guarantees protection against suspension. Use authorized platform integrations where available;
do not use this bot for unsolicited messaging, scraping or mass outreach. Stop the service
and review account restrictions in the official application if WhatsApp reports a restriction.

| Optional setting | Default | Behavior |
| --- | --- | --- |
| `PRAECO_TYPING` | `true` | Shows composing presence during verified commands and before outgoing messages; then clears it. |
| `PRAECO_TYPING_MIN` | `4s` | Minimum display time for successfully started composing presence (0s–4s). Time already spent processing counts toward this interval, so at most four seconds of extra wait are added. Fixed UI timing, not simulated human behavior or an anti-ban guarantee. |
| `PRAECO_USER_COOLDOWN` | `4s` | One accepted normal command per verified member per interval, shared across private/group chats and known PN/LID aliases. Rejected commands are silent; 0s disables the cooldown. |
| `PRAECO_MENTION_DAILY_LIMIT` | `3` | At most this many collective notice/reminder reservations per local calendar day. Additional notices are sent without collective mentions. The existing 5-minute collective mention cooldown remains. A failed collective send still reserves a slot; retrying the same notice does not consume another. |
| `PRAECO_FAILURE_THRESHOLD` | `3` | Consecutive ordinary delivery failures before the automatic circuit pauses. |
| `PRAECO_FAILURE_PAUSE` | `15m` | Automatic pause duration. A successful delivery after expiry clears the ordinary failure count. |

A bounded FIFO queue serializes all outbound messages (including both groups, private
replies, scheduled notices and challenge solutions). After a transmission attempt, the
next attempt waits until a randomly selected 4–5 second interval has elapsed. There
is no hourly or daily message quota, and an idle queue does not add a fresh spacing
delay to the first message. With typing enabled, the composing display runs concurrently
with the spacing timer: the later of the two deadlines determines when the next text
can be sent, rather than adding the delays. Network/API latency and queued work can
make the actual interval longer. Canceled or suspended jobs are not transmitted. The
spacing applies even if composing is disabled. Duplicate verified inbound events and acknowledged outbound message IDs are recorded
locally. Inbound event IDs expire after 48h; the existing persisted announcement/job IDs
also remain stable across retries. Delivery cannot be guaranteed exactly once if the process
crashes between WhatsApp's acknowledgement and the local database write.

The current monarch, verified against the private governance register and live group
membership, can send these commands **only in the bot's private chat**. They are not
shown in the group help or regular private secretariat help:

- `!$siste` — suspend normal commands, automated notices and outbound messages.
- `!$resume` — remove manual suspension only.
- `!$status` — view safety status privately.

Manual suspension survives container restarts. The control acknowledgement/status is
the only exception to the manual suspension; it cannot bypass automatic or platform
restrictions. Already-in-flight operations cannot be recalled, unsent announcements may
remain pending, and scheduled reminders past their existing grace period expire.

Explicit platform denials (including rate-over-limit, forbidden delivery or permanent
disconnect) latch a persistent safety block, disconnect the client, and prevent service
startup from reconnecting. The monarch cannot clear it via chat; do not automatically
re-pair or switch accounts to bypass it. Review the account in the official application
and stop unauthorized automation. Inspect the state without connecting to WhatsApp:

```bash
docker compose run --rm praeco safety-status
```

All protection state is kept in the existing private Docker data volume. Do not delete
the volume to circumvent the block. No new GitHub permissions or tokens are required.

## Provocationes — on-demand intellectual challenges

The bot supports one active challenge in the configured challenge group. The question bank and
answer keys live **only in the private administration repository**. Set
`PRAECO_PROVOCATIONS_PATH` (default `PROVOCATIONES.json`) to its path. If the file
is missing or invalid, challenges are unavailable but other features continue to work.
A separate optional private file, `PRAECO_CURIOSITIES_PATH` (default
`CURIOSITATES.json`), holds general-knowledge questions with discipline
`curiositates`. Older deployments can keep reading the original bank until
upgraded; if the optional file does not exist, normal challenges still work.
No AI API is called; new exercises are loaded directly from the private repository.

- `!$provocatio` — random challenge.
- `!$provocatio logica` — filter by subject.
- `!$provocatio provectus` — filter by difficulty.
- `!$provocatio grammatica intermedius` — combine filters in either order.
- `!$provocatio curiosidades` or `!$cur` — choose a general-knowledge question.
- `!$cur historia 10min` — choose a category and deadline. Use `!$cur ajuda` for available category names.
- `!$provocatio logica intermedius 15min` — choose a 15-minute deadline.
- `!$provocatio 20` / `!$provocatio 20m` / `!$provocatio 20 minutos` — set the deadline for a random question.
- `!$provocatio ajuda` — list all subjects and difficulty levels.
- `!$provocatio-status` — view the active challenge and remaining time.
- `!$solutio` (alias `!$resolutio`) — reveal the answer and close the challenge. Only the original requester
  (verified account aliases), a WhatsApp group administrator, or the current verified
  monarch can reveal early.
- `!scur` — close only a curiosity round, using the same permissions and scoring workflow.
- `!$persona` — view your profile and completed curiosity scores.
- `!$persona @member` — view another current group member's profile using a real mention.
- `!$classificatio` or `!$cur ranking` — general curiosity leaderboard.
- `!$classificatio historia` or `!$cur ranking historia` — category leaderboard.
- `!$classificatio hebdomadalis [area]` — current calendar week (Monday to Sunday).
- `!$classificatio menstruus [area]` — current calendar month.
- `!$classificatio hebdomadalis-praeterita [area]` / `!$classificatio menstruus-praeteritus [area]` — previous week/month.
- `!$classificatio historicus [area]` — all-time leaderboard (default).
- `!$honores` — list intellectual distinctions; earned titles appear in `!$persona`.
- `!$classificatio ajuda` — list the areas and periods. Use `generalis` specifically for the
  general-knowledge category and no argument (or `geral`) for the overall ranking.

### Anagramma — word game

- `!$anagramma` or `!$anagramma pt` — unscramble a Portuguese word.
- `!$anagramma latim` (or `la`) — unscramble a Latin word.
- `!$anagramma solutio` — reveal and close the round; requester, administrator or verified monarch only.
- `!$anagramma ajuda` — instructions.

The bot sends shuffled letters and a clue. Members must reply to that specific
message with the word (case and accents do not matter). The first correct answer
wins; incorrect guesses are silent. After two minutes, the solution is revealed
automatically. One Anagramma can be active at a time; its quoted replies and
solution command are independent of Provocatio. Anagramma does not modify
curiosity profiles, points, or rankings.

The bundled, editable `internal/anagram/words.json` contains 94 original clue
entries (60 Portuguese, 34 Latin), without group-specific data or API calls.
Words do not repeat within each language until the bank is exhausted during a
running session. Anagramma rounds and word rotation are in memory and reset on
restart. When configured, the dedicated Certamen group hosts the game. Messages
use the existing WhatsApp safety, typing and delivery queue.

### Calculus — mental arithmetic

- `!$calc` or `!$calc medio` — moderate mental arithmetic (e.g. 17 × 6).
- `!$calc frac [facil|medio|dificil]` — exact fractions and fraction operations.
- `!$calc seq [facil|medio|dificil]` — find the next number in a generated sequence.
- `!$calc enigma [facil|medio|dificil]` — original, parameterized mathematical word problems.
- `!$calc facil` / `!$calc dificil` — arithmetic difficulty (all modes default to medium).
- `!scalc` (or `!$calc solutio`, `!$calc resolutio`) — close early; requester, group administrator or verified monarch only.
- `!$calc perfil` — own mathematics statistics and earned honors.
- `!$calc ranking` — mathematics-only leaderboard (top ten current members).
- `!$calc conquistas` — scoring and all achievement requirements.
- `!$calc ajuda` — instructions.

The riddle catalogue adds fourteen randomized families: ages, proportions,
combinations, probability, geometry, average speed, joint work, remainders,
coin systems, pigeonhole principle, exponential growth, digit counting,
inverse operations, and clock angles. The previous riddles remain available;
non-integer answers are accepted as exact fractions.

One round remains open for one minute even after a correct answer. Members
reply to the exact challenge message with a numeric result (integers, decimals
with comma or point, or fractions). Only the first valid numeric answer per
verified member counts, regardless of correctness. Equivalent fractions and
decimals are compared exactly, not approximately. Wrong answers are recorded
silently; no correctness feedback is given before closure. At resolution or
expiry, the bot sends the correct answer, a brief explanation where applicable,
all correct responders ordered by inbound response time, and incorrect
responders with their answers and times. A short bounded drain period after
expiry allows already queued answers to be verified without extending the
submission deadline. Large results use the shared queue and stable message IDs.

All problems are generated locally. No external API or additional configuration
is needed. Only one Calculus round can be active at a time, independently of
other games. Open rounds are held in memory and void on restart. Closed-round scores
and earned honors persist in the existing SQLite state volume, independently
of curiosity and duellum. Grading is atomic and idempotent by round ID.
An unanswered round has no effect on a member's score or streak.
Correct answers earn 60/100/150 points by difficulty, plus a linear time
bonus of up to 50% of the base; incorrect answers lose 15/25/37 points.
Reference times (easy/medium/hard) are 15/25/40s for arithmetic,
20/30/45s for fractions and sequences, and 30/45/60s for riddles.
An answer is rapid when correct within half its reference time.
Honors reward cumulative correct/rapid/hard answers, best correct streak,
and mastery across all modalities. Only newly completed rounds are scored. Certamen
routing, command help, safety, typing and delivery settings remain in effect.

### Aenigma — logic and reasoning

- `!$enig` — a random multiple-choice riddle.
- `!$enig logica|verdade|silogismos|parentesco|atencao` — select a category.
- Add `facil`, `medio` or `dificil` to filter by difficulty (some categories do not yet contain every level).
- `!senig` — close only Aenigma (requester, administrator, or verified monarch).
- `!$enig perfil`, `!$enig ranking`, `!$enig conquistas`, `!$enig ajuda`.

The embedded, editable public bank `internal/calculus/aenigma.json` contains 50
questions (10 in each of five categories), four answer options and an explanation
per question. Correct option indices are zero-based; choices are randomly
permuted at runtime without changing the correct answer. Eligible questions are
rotated without repeats until the selected pool is exhausted (in-memory).
The entire game works locally without an AI API.

Reply to the exact prompt with A, B, C or D. Only the first valid answer per
verified member counts. The answer windows are 60s for deduction and
truth-tellers, 45s for syllogisms, 30s for kinship and 20s for attention.
Correct answers earn 60/100/150 points by difficulty plus a linear speed bonus
up to half the base, normalized to the category's answer window. Wrong answers
lose 15/25/37 points. No answer is neutral. Achievements, profile and leaderboard
are separate from Calculus, Curiositates and Duellum, even though the timed
round engine and SQLite schema are reused with an isolated scope.

Calculus and Aenigma use the acknowledged prompt-send time when available.
The deadline cuts off new answers, but on-time queued answers may be verified
for up to 20 seconds after closure. Results are graded atomically, and result
messages retry with stable IDs. The next same-game round waits for its previous
result to be delivered, avoiding interleaving and duplicate awards. Open rounds
are lost on restart; completed scores persist in the data volume.

### Fabula — collaborative storytelling

- `!$fabula [medieval|absurda|humoristica|filosofica]` — open a story, with a random style if omitted.
- `!$fabula iungere` — join in arrival order.
- `!$fabula incipere` — start early (organizer, group administrator or verified monarch).
- `!$fabula status` — inspect the participants, current turn and time remaining.
- `!$fabula omittere` — skip the current turn (current player, organizer, administrator or verified monarch).
- `!$fabula finis` — end early and publish the story (organizer, administrator or verified monarch).
- `!$fabula ajuda` — instructions.

The organizer is automatically the first participant. Registration stays open for 90 seconds,
then starts automatically with 2–8 players; without two players the story closes.
The bot chooses from 24 original opening lines across four genres. Each player gets
two turns in registration order, with 60 seconds to reply to their specific prompt
with a single contribution of 3–200 characters. Missed turns are skipped automatically.
Only the current verified participant's quoted reply is accepted. At the end, the bot
publishes the complete collaborative story in order, attributing every contribution.
Long stories are split between contributions, and their messages use the same guarded
typing and delivery queue as all other messages.

No AI API, scoring, private repository access or additional configuration is needed.
Fabula is independent of the other games; its active story and recent opening history
are stored in memory and reset on restart. The story is shared only in the configured
game group, not published to GitHub, and the bot does not retain a permanent archive.

### Duellum — individual intellectual competition

- `!$duellum @member [discipline]` — challenge a verified member using a real WhatsApp mention. Choose logica, grammatica, rhetorica, philosophia, poetica, mathematica, curiositates, or mista (default).
- `!$duellum accepto` / `!$duellum recuso` — only the challenged member may accept or decline.
- `!$duellum concedo` — withdraw or concede; `!$duellum status` — current score.
- `!$duellum ranking` — persistent Elo leaderboard and distinctions; `!$duellum ajuda` — instructions.

There is one duel at a time. The invite expires after 60 seconds. Five multiple-choice
questions are shown in the game group; the first valid submission, made privately
by sending just the chosen letter (e.g. `B`, or optionally `!$duellum B`),
is final. The 30-second timer starts only after the question is delivered. Answers are
recorded silently and both choices are revealed only when the turn ends. The bot binds each incoming answer to the current round internally; duplicate events and stale round tokens are rejected. Correct
answers earn one point; missed or incorrect answers earn zero. Up to three distinct
tie-break rounds are available; a remaining tie counts as a draw. A wholly unanswered
duel is void. Declined/expired invitations do not change ratings.

The private question bank `DUELLA.json` (configure `PRAECO_DUELS_PATH`) uses
the existing version-1 question format, with A–E choices and an answer beginning
`Alternativa X.`. Each discipline needs at least eight distinct graded questions.
Keys stay in the private administrative repository. The independent Elo starts
at 1500 (K=32), with results and current members' rankings persisted in SQLite.
Titles are unlocked at one, ten, 25 and 100 wins, and ten consecutive wins.
No curiosity scores are changed. One durable reservation and one atomic
settlement per duel ID prevent duplicate points; unfinished duels are voided
without rating changes at restart. Duels share the existing WhatsApp send queue.

The process also takes an exclusive OS file lock on its data volume before
opening a WhatsApp session, preventing another `run`, `pair` or `groups` process
from using that same volume concurrently. Keep exactly one deployment and the
same data volume; independent copies of the volume cannot share this lock.

### Dedicated Certamen group

Create a separate WhatsApp group, add the linked bot account, and copy its JID
using `docker compose stop praeco` then `docker compose run --rm praeco groups`.
Keep your existing main `PRAECO_GROUP_JID` unchanged and add to your private `.env`:

```dotenv
PRAECO_CERTAMEN_JID=your-certamen-group-id@g.us
# Optional daily schedule, in PRAECO_TIMEZONE:
PRAECO_CERTAMEN_TIMES=12:00,18:00
```

Restart with `docker compose up -d --build`. Keep the existing named volume;
finish any open challenge **before** changing the challenge group. An unfinished
challenge cannot be moved between chats and is discarded at route change, but all
completed scores, aliases and question rotation remain in the original namespace.
When the Certamen JID is unset, legacy single-group operation remains available.

Only Certamen receives questions, solutions, quoted quiz, anagram or Calculus answers, and Fabula stories. The main group
keeps moderation, governance, scripture, notices and calendar functions. Both
groups can query profiles, honorary distinctions and the same leaderboard of
verified current Certamen participants. The Certamen help lists only game commands;
institutional write commands are ignored in that group. Certamen membership should
be managed by the institution (it is not automatically synchronized across groups).

Scheduled rounds are opt-in. Each configured time opens one random graded curiosity
with a five-minute deadline. If another round is open, the slot is skipped. The
schedule is daily, uses the configured timezone, does not replay missed slots after
downtime, and persists claims to avoid duplicate scheduled starts on restart.
Only a current WhatsApp administrator or verified monarch may reveal a scheduled
round early; otherwise it expires normally. Empty schedule disables automatic rounds.

Weekly and monthly rankings are calculated from completed answers submitted during
each local calendar period; no points are deleted at boundaries. The previous
period can also be consulted, using the current Certamen roster. Rankings remain
available per category. The absolute historical score is unchanged.

Honorary distinctions are earned from cumulative correct answers. The highest
title in each series appears in the profile: Tiro (10), Studiosus (50), Magister
Certaminis (150); Peritus (20 in one area) and Peritissimus (50 in one area).
They do not grant roles, permissions or administrative privileges.

### Graded curiosity rounds and member profiles

For multiple-choice curiosities only, reply **to the bot's original question message**
with one letter A–E (case-insensitive). Unquoted letters, replies to another message,
late answers, and nonmembers are ignored. Only the first valid answer per verified
member per round counts; responses are silent and do not consume the command cooldown.
This includes the question selected by an unfiltered random challenge if it is a curiosity.
At expiry or early solution, the bot publishes the answer, both lists of participants,
their choices, response times and points, and highlights the fastest correct responder(s).
Correct answers are ordered by response time. If displayed times tie, actual receipt timestamps decide, then database insertion order as a final tie-breaker. Members who did not answer are not counted as wrong. Other subjects
and legacy free-text curiosities remain ungraded.

The bank stays compatible with older releases. An optional companion file named
`CURIOSITATES_CATEGORIAS.json` (derived from the bank path by replacing
`.json` with `_CATEGORIAS.json`) maps question IDs to categories:
`{"version":1,"categorias":{"example-id":"historia"}}`.
Valid categories: historia, geographia, astronomia, scientia, philosophia, artes,
religio, linguae, mathematica, generalis. Unmapped new questions default to
generalis. The category is frozen in the challenge snapshot and stored with each
answer, so a later recategorization does not change past scores. Prior completed
answers without stored category remain in the general score and appear as
unclassified history, because their original question identity was not retained.
The profile includes per-area accuracy and points for areas with participation.
Leaderboards rank current, verified group members with completed answers by accumulated
net points (base correct-answer points plus speed bonus minus penalties). Equal points share the same
position. The first ten are displayed, along with the requester's position when ranked.
Former members and open challenges are excluded. General rankings preserve all historical
points; area rankings include only answers recorded in that category.

The existing version-1 private bank format is unchanged: the last five lines of
`enunciado` are `A - ...` through `E - ...`, and the first line of `resolucao`
is `Alternativa X.` (X is the correct letter). Keys never appear in question messages.
Profiles calculate percentage as correct / completed answers, show zero participation
as no recorded answers, and read current institutional roles from the private
governance roster. The separate WhatsApp admin flag is also shown. Current group
members can query profiles within their current configured group (main or Certamen).

Scoring is separate from accuracy. Each correct answer earns 100 base points.
Only the three fastest correct answers in each round receive the podium bonus:
first +50, second +25, third +10; all other correct answers receive 100 points.
New multiple-choice rounds deduct 40 points for each wrong answer. Unanswered
questions do not affect the profile. The total can become negative; scores are
never clamped to zero. The rule is frozen when a round opens, so old completed
rounds and rounds already open before the upgrade retain their original
zero-point rule for wrong answers. Penalties are counted only after a round
is finalized, just like positive points. Honorary distinctions continue to
depend on cumulative correct answers, independent of net points.
If fewer than three participants answer correctly, only the available places are
awarded. Bonuses are determined on closure (manual solution or expiry), not
when an answer arrives. Among equal times rounded to a tenth of a second,
the actual receipt timestamp (milliseconds) decides, then insertion order.
Elapsed time is measured from confirmed question delivery to receipt of the
reply event by the bot (before queueing, group membership lookup or database
work); timing is approximate and includes network latency. Only valid responses
processed before the challenge closes count.
Profiles show net points, base points earned from correct answers, accumulated speed bonus, points lost due to errors, average response time,
average correct response time and fastest correct answer.
Already graded rounds retain their original points. Historical answers with no recorded time are not
eligible for a newly awarded speed bonus. No timing value is invented.
### Illustrated winner and podium cards

- `!$victor [period] [area]` shows the current positive-score leader (or the
  winner of a finished period). Tied leaders share their position.
- `!$podium [period] [area]` shows up to three positively scored members in
  ranking order, retaining equal ranks. If more members tie at the cutoff, the
  caption points to the text ranking. A nonpositive score cannot earn a podium.
- Examples: `!$victor mensal`, `!$podium semanal historia`,
  `!$podium menstruus-praeteritus`. The default is all-time, all areas.
- Send a regular image (JPEG, PNG or WebP, up to 8 MiB and 4096×4096 pixels)
  with the caption `!$imago` to set your own profile portrait. In either configured
  group, or in the bot's private chat if you are a verified main-group member.
  A new upload replaces the old one. Quoted and view-once pictures are not
  downloaded. The custom photo is used in `!$persona`, `!$victor` and `!$podium`
  and takes precedence over a WhatsApp profile photo.
- `!$imago` without an image shows the current source and instructions.
  `!$imago permittere` authorizes reuse of the member's own visible WhatsApp
  profile photo in the illustrated rankings if no custom image is set.
  `!$imago delere` (or `!$imago revocare`) removes the custom image and disables
  the WhatsApp photo fallback. Already sent images cannot be recalled.
  Only the verified member can set, replace or remove their own portrait.

Cards are rendered locally in Go using an original burgundy, parchment and gold
medieval-inspired layout. Docker installs DejaVu Serif; standalone binaries
have bundled Go-font fallbacks. The image includes a member's rank, net score,
accuracy and honorary distinctions (lifetime titles, even for period rankings);
the message caption lists all titles. Custom portraits are cropped centrally,
re-encoded as 512×512 JPEGs without original metadata and stored in the existing
local SQLite state database (Docker's persistent data volume), never in GitHub.
Protect database backups accordingly. WhatsApp profile-photo URLs and
downloaded originals are not persisted; generated cards are not stored.
If neither a custom image nor an accessible authorized WhatsApp photo exists,
cards use a stylized book seal. Portrait downloads are size/time limited,
and media messages use the same guarded, globally paced outgoing queue as text.
No new token is required.

### Daily Catholic liturgy

The main group can request today's liturgy with `!$liturgia`. The public
command returns the principal celebration, liturgical color and reading
references, with a link to the official Edições CNBB daily lectionary. When
the Gospel is a complete contiguous passage and fits the message, the bot
adds the historic Figueiredo translation from Emendatio (explicitly labeled,
not the official liturgical translation); unsupported, long or unavailable
passages remain linked to the official reading. The calendar metadata uses
the public [Liturgia Diária v3 API](https://github.com/Dancrf/liturgia-diaria)
with explicit local date queries and source credit. Modern lectionary texts
are not republished from the metadata API.

Only the current verified Monarca may configure automatic delivery, in
the bot's **private chat**. WhatsApp administrator status alone is not enough.
These scheduling instructions are not advertised in public help.

| Private command | Purpose |
| --- | --- |
| `!$liturgia 07:00` | Enable or change daily delivery time |
| `!$liturgia` | Check the configured time and next scheduled delivery |
| `!$liturgia suspende` | Disable automatic delivery |

It starts disabled. The chosen time uses `PRAECO_TIMEZONE` (default
America/Sao_Paulo), and is saved in the existing persistent SQLite database.
Scheduling sends to the main group only, without collective mentions. A
new time already passed today starts tomorrow; changing it after today's
successful delivery also starts tomorrow. The bot polls every ten seconds,
retries temporary failures within fifteen minutes using the same persistent
message ID, and never backfills yesterday. Manual lookup does not count as an
automatic delivery. Existing safety pauses and the shared outbound queue
remain in effect. No extra token or .env modification is needed.

## Grupo administrativo: admissões e comunicações

Configure `PRAECO_ADMIN_GROUP_JID` com o JID de um grupo **restrito à equipe**, distinto dos grupos principal e Certamen (consulte `praeco groups`). A configuração vazia desativa ambos os recursos. O bot precisa estar nesse grupo. Não use um grupo público.

- O Praeco verifica `ADMISSOES/<uuid>.json` no repositório privado administrativo, usando a mesma autenticação e intervalo de monitoramento já configurados. Cada arquivo válido é encaminhado uma vez por registro (inclusive candidaturas pendentes na primeira execução), incluindo o WhatsApp e o e-mail de contato quando informados. Os registros legados sem WhatsApp continuam válidos. Edições posteriores não geram novos avisos. A fila SQLite persiste entre reinicializações, reutiliza IDs de mensagens e aguarda a conexão; a entrega exatamente uma vez não pode ser garantida pelo WhatsApp em caso de falha entre envio e confirmação.
- `!$epistula sugestão | texto`, `!$epistula proposta | texto`, `!$epistula dúvida | texto`, `!$epistula relato | texto` ou `!$epistula texto`: envia uma comunicação identificada à equipe. Qualquer membro verificado do grupo principal pode usá-lo no grupo ou no privado; para discrição, prefira o privado. O bot confirma somente após confirmar o envio. Não cria Issues, não publica suas mensagens no repositório oficial.
- Mantenha `ADMISSOES/` abaixo de 1000 arquivos ativos; ao arquivar registros antigos, mova-os para uma pasta privada fora desse diretório. O monitor não lê outras pastas.
- Os registros de admissão contêm dados pessoais: não publique, compartilhe ou copie para o repositório público. Não exponha o token. O envio usa a mesma fila, pausas e proteção de mensagens já existentes.
