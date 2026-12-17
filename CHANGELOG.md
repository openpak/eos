# Changelog — eos

`git log` stays the source of truth; this file is the readable summary.

## v0.8.0 — 2026-12-17

- Add opt-in Among Us Rewards wallet (`cmd/eosd/among_wallet.go`) gated by `AMONG_US_REWARDS_DEPLOYMENT` with `REWARDS_EVENTS_URL` and `REWARDS_EVENTS_KEY[_FILE]`:
  - `GET /inventory/v2/{deployment}/players/{playerId}/profile` returns linked `/beans/normal` balance and verified unlocked items across `/hats/unlocked`, `/skins/unlocked`, `/visors/unlocked`, `/pets/unlocked`, and `/nameplates/unlocked` (`Cache-Control: no-store`; frozen/unlinked accounts receive zero beans and no unlocked items).
  - `POST /api/user/redeem-currency` fails closed with `403` when disabled (removing the zero-cost response), and when enabled redeems verified items at their exact expected Bean price via deterministic `trans_id`.
  - Support optional `AMONG_US_REWARDS_CATALOG_FILE` (Rewards import JSON) to load deliverable Bean-priced entries across all five slots (defaulting to `hat_bsb2_watermelon` at 500 Beans when unset), plus `tools/catalog/gen_among_rewards.py` to generate the import JSON from the local Switch build's ReferenceDataGroup bundle and Addressables catalog.

## v0.7.2 — 2026-12-14

- Handle termination during service restarts. Allow active requests up to six seconds to finish. Long-lived connections can close at the deadline.

## v0.7.0 — 2026-11-04

- Account erasure (prds#120): `DELETE /internal/accounts/{account_id}/data` on the health listener (22621,
  `Authorization: Bearer $ACCOUNT_ERASE_KEY`; unset key = 503). Removes the account's `eos_accounts`,
  `eos_invites` (sent and received), `eos_owners` (PUID and Epic id maps, found through `eos_accounts` and the
  core's switch links) and the memory caches; idempotent; logs one `account erased` line. Friends, requests
  and blocks are the core's. Nothing authored is kept: eosd stores no content.

## v0.6.1 — 2026-11-03

- One log line per request: `http <method> <path> -> <status> <ms>ms` (ids in the path replaced by tags),
  on the API and the health listener; `/healthz` skipped. Query strings, header names and body shapes
  are no longer logged, including on unhandled requests.

## v0.6.0 — 2026-11-03

- Among Us friends, friend requests and blocks now read and write the account core's Social service
  (`ACCOUNT_GRPC_ADDR`, `ACCOUNT_INTERNAL_KEY`) instead of an in-memory graph; they are network-wide.
  The PUID <-> core account map, friend codes, the pending-deletion flag and lobby invites are in Postgres
  (`eos_accounts`, `eos_invites`). `blocked_by` is always empty (the core never says who blocked you).
  Restart test against a real Postgres.

## v0.5.0 — 2026-11-03

- `GET /internal/v1/owner/<id>` on the health listener: BAAS user id for a PUID or an Epic account id
  (Fall Guys' catapultd logs in with the Epic account id).

## v0.4.0 — 2026-11-03

- The PUID -> BAAS and Epic account -> BAAS maps live in Postgres (`EOS_DATABASE_URL`, table
  `eos_owners`), memory is only a cache; restart test against a real Postgres
  (`EOS_TEST_DATABASE_URL`).

## v0.3.0 — 2026-11-03

- Connect login remembers PUID -> BAAS user id (memory), served to Impostor on
  `GET /internal/v1/puid/<puid>` (health listener, `EOS_INTERNAL_KEY`) so Among Us rooms can
  report `game_sessions.among-us` to rewards. eosd itself sends no rewards events: lobbies are
  not served yet, and TMNT sessions are already counted by switch-nex (docs/deploy.md).

## v0.2.0 — 2026-11-02

- Release from main; replaces the hand-built production image.

## v0.1.0 (2026-10-10)

- eosd: first code. SDK config document (default and per-product), OAuth token endpoint
  (client credentials; Connect `external_auth` on the Nintendo NSA id_token through nx-baas,
  device ids), JWKS, KWS age gate and permissions, telemetry sink, shape-only logging of
  everything else.
- eosd: Among Us's account backend `backend.innersloth.com` (friend codes derived from the
  PUID, in-memory friends, requests, blocks, lobby invites).
- Deployed as `openpak-eos` behind Traefik (`api.epicgames.dev`, `backend.innersloth.com`).
- docs: SDK 1.16 boot sequence measured on Among Us (protocol.md §5); `docs/among-us.md`; TMNT
  Harbor fault.

## Before v0.1.0

- ports: block 22620-22629 registered in the workspace `ports.md` (22620 TLS listener, 22621 health).

- seed: `servers/eos`, AGPL-3.0-only, clean-room gate. Supersedes `servers/fall-guys`;
  its study and evidence plan carried as `docs/fall-guys.md` and
  `docs/fall-guys-evidence.md`.
- docs: EOS on Switch protocol notes and provenance; TMNT: Shredder's Revenge record
  (2026-09-24: SDK reaches the backend, blocked on the SDK config document).
