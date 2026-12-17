# Among Us

Title `0100B0C013912000`, update 2026.18.0 (v3997696). Unity IL2CPP; EOS SDK 1.16.4 as
`Data/Plugins/EOSSDK-Switch-Shipping.nro`, loaded at runtime. Its matchmaker and game server are
Impostor (`platforms/switch/games/among-us`). Harbor verification on 2026-12-16 used Switch build 7239
with the matching OpenPak Switch Patcher overlay.

## Sign-in and matchmaking

Harbor completed EOS Connect sign-in, the first-run prompts and the
Innersloth account request. The account indicator turned green. The
matchmaker accepted the user and game requests, and the host entered
a private room on Impostor over UDP 22603. Joining from a second account
and completing a match still need verification.

## The Innersloth backend as eosd answers it

Paths and JSON names are the game's own, read from its IL2CPP metadata (string literals and
`[JsonProperty]` arguments): `user/username`, `user/friends`, `user/friends/received-requests`,
`user/friends/request`, `user/friends/request-by-friendcode`, `user/blocks`,
`user/lobby/invites`, plus `user/report-player`, `user/accounts/deletion`,
`user/redeem-currency`, `user/validate-receipt[-batch]`. Bodies are
JSON:API shaped, `{"data":{"type":…,"attributes":{…}}}`; a friend code is
`{"username","discriminator"}`. Authorization is the EOS token eosd minted (checked with eosd's
own key).

- The friend code is derived from the PUID (two short words and four digits), so it never
  changes and needs no storage. Renaming is accepted and ignored.
- Account core stores friendships, requests and blocks. PostgreSQL holds
  the account mapping, pending deletion flag and lobby invites.

## Inventory and Rewards

`eosd` now implements opt-in Rewards-backed handlers for:

- `GET /inventory/v2/{deployment}/players/{playerId}/profile` (on `api.epicgames.dev`): validates the EOS Connect access token or Switch ID token (`iss`, `pfdid`, `sub`, `exp`) and returns `/beans/normal` from the linked OpenPak Rewards balance plus `/hats/unlocked` for verified owned items (`Cache-Control: no-store`). Unlinked or frozen accounts receive `0` Beans and no unlocked hats; Rewards outages return `503`.
- `POST /api/user/redeem-currency` (on `backend.innersloth.com`): fails closed with `403` when `AMONG_US_REWARDS_DEPLOYMENT` is unset (no zero-cost grants). When enabled, it only accepts verified items at the exact Bean price shown by the supported build (currently `hat_bsb2_watermelon` at `500` Beans) and debits Rewards once via a deterministic `trans_id`. Already-owned retries return `200` with `item_cost: 0`.

Both routes stay disabled unless `AMONG_US_REWARDS_DEPLOYMENT`, `REWARDS_EVENTS_URL`, and `REWARDS_EVENTS_KEY` (or `REWARDS_EVENTS_KEY_FILE`) are configured. Keep Rewards checkout disabled in production until the displayed balance, purchase receipt, and ownership after a restart are verified in Harbor. Stars and platform receipts remain separate.
