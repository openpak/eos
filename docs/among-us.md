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

The game requested `GET /inventory/v2/{deployment}/players/{playerId}/profile`
during sign-in. This route is unhandled. The native shop opened with zero
Beans and Stars and listed hats for 500 Beans. The existing
`user/redeem-currency` handler returns a zero-cost response. It neither
debits Rewards nor records durable ownership. No purchase was made.

Keep Rewards checkout disabled until the authenticated inventory, displayed
balance, server-validated price, purchase receipt and ownership after a
restart have all been verified. Stars and platform receipts remain separate.
