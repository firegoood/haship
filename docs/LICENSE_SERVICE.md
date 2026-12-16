# License service (removed in this fork)

This fork does not talk to the author's license service. The panel never sends
its license key, machine hash or version to `pdnczone.com`/`pdnczone.ir`, and no
signed license statement is fetched, cached or honoured.

What remains, entirely local and offline:

- `panel/license.go`: the Ed25519 license check (trusted public keys, machine
  binding, `expires_at`, Pro features). Unchanged from upstream.
- `hashem license activate|deactivate|status` and Settings → License work offline
  as before.

Removed relative to upstream v3.4.0:

- `panel/license_status_fetch.go` — the six-hour check-in (`/v1/status`) and the
  anonymous no-license ping (`/v1/ping`).
- `panel/license_status.go` — signed statement parsing, `license_status.json`
  cache, and the `licenseStatusDenies` hook in `verifyLicenseKey`.
- `panel/license_lock.go` — the service-driven lock, `E-LIC-07`, the `hashem
  license lock|unlock` CLI and systemd drop-in lock. A license whose local
  `expires_at` passes still fails `verifyLicenseKey` / `hasPro` like before v3.3,
  but it no longer stops the tunnels or locks the panel.
- the `pdnczone.com`/`pdnczone.ir` entries in the tunnel egress allowlist
  (`panel/tunnel_egress.go`); the relay only reaches Telegram and Cloudflare.
- the `lock` field in `GET /api/license`, `E-LIC-07`, the lock popup in
  `panel/app.js`, and their Persian strings.
- `panel/testdata/license_status_fixture.json` and the status-service tests.

The `AGENTS.md` license notice, license checks, trusted public keys and Pro
gates are untouched; this fork simply does not phone home.
