# Notesnook Go sync prototype

A loopback-only, single-account development server. It implements the JSON SignalR handshake on a direct WebSocket at `/hubs/sync/v2`, transactional `PushItems` for encrypted note envelopes, and `RequestFetch` with acknowledged `SendItems` callbacks. Fetch streams a full note snapshot, one envelope at a time. Repeating a push replaces the same note by ID. Concurrent edits use the last committed write. Each database belongs to one account and everyone holding its token can access its notes.

## Start the standalone preview on Linux

Run `./run-local.sh` as your normal user. It requires Go, PostgreSQL (including initdb and pg_ctl), openssl and flock. The launcher keeps its database, private socket and generated credential under `.local/`. Re-running it reuses that state. Ctrl-C stops the Go service. To also stop the project database, run `pg_ctl -D "$PWD/.local/data" -w stop` from the project directory.

## Run locally

Install Go 1.22+ and PostgreSQL. With a local PostgreSQL instance running and a role allowed to create databases:

```sh
createdb notesnook_dev
export DATABASE_URL='host=/var/run/postgresql dbname=notesnook_dev sslmode=disable'
export SYNC_TOKEN="$(openssl rand -hex 32)"
go run -buildvcs=false .
```

Adjust the socket directory in DATABASE_URL to match your PostgreSQL installation. Check readiness with `curl http://127.0.0.1:5264/health`. The WebSocket expects an Authorization header containing Bearer followed by the token.

## Test

`go test -v ./...` checks framing, handshake, authentication rejection and, when initdb and postgres are on PATH, SQL persistence across backend restarts. Run as a non-root user.

For the two-device WebSocket integration test use a fresh, empty disposable database. This test writes a fixture and expects that to be the only note.

```sh
createdb notesnook_test
TEST_DATABASE_URL='host=/var/run/postgresql dbname=notesnook_test sslmode=disable' go test -v -run TestTwoDevices
```

## Compatibility

This is the first storage and transport slice. The official apps still need identity integration, additional hub methods and item types, incremental device tracking, and client transport verification. Attachments, event notifications and Monograph are pending. The token is a local testing credential. Use synthetic data.

[Upstream hub contract](https://github.com/streetwriters/notesnook-sync-server/blob/master/Notesnook.API/Hubs/SyncV2Hub.cs)

## Test connection in a Notesnook client

Start the server using the database and token from Run locally. Enable the three auxiliary discovery listeners for a standalone connection test:

```sh
INSTANCE_NAME='Home lab' DISCOVERY_PREVIEW=1 go run -buildvcs=false .
```

In a named Cloudflare Tunnel, map each public hostname to its loopback HTTP service. Run cloudflared on the same host as the Go process.

| Client field | Example public URL | Tunnel service | Probe |
|---|---|---|---|
| Sync | https://sync.example.com | http://127.0.0.1:5264 | /version |
| Auth | https://auth.example.com | http://127.0.0.1:8264 | /version |
| Events | https://events.example.com | http://127.0.0.1:7264 | /version |
| Monograph | https://publish.example.com | http://127.0.0.1:6264 | /api/version |

In a fresh logged-out client profile, open Settings → Customization → Servers, enter the four public base URLs and select Test connection. Each probe returns a service ID, numeric version 1 and the instance name. This preview implements discovery only for the three auxiliary services. Sign-in, event delivery and publishing require their service implementations. Leave DISCOVERY_PREVIEW unset when using upstream services on those ports.

[Client compatibility version](https://github.com/streetwriters/notesnook/blob/master/packages/core/src/utils/constants.ts) · [Version response format](https://github.com/streetwriters/notesnook-sync-server/blob/master/Streetwriters.Common/Extensions/AppBuilderExtensions.cs)

### Single-host tunnel

With discovery preview enabled, route the whole hostname `notes.gaurishhs.xyz` to `http://127.0.0.1:5264`. Leave the tunnel path filter empty. Enter the HTTPS base URLs ending in `/sync`, `/auth`, `/events`, and `/monograph` in the respective client fields. Omit trailing slashes. For example, the events probe is `https://notes.gaurishhs.xyz/events/version`.
