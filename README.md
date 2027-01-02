<p align="center">
  <img src="web/public/favicon.svg" width="64" height="64" alt="">
</p>
<h1 align="center">Quick Delivery · File transfer, chat and calls</h1>
<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a> · <a href="https://hub.docker.com/r/wkcv5/quick-delivery">Docker Hub</a> · <a href="LICENSE">MIT</a>
</p>

Self-host a temporary room to send files, chat or make voice and video calls. Create a room in your browser and invite someone with a QR code or a six-character code. They enter the room password to join. No accounts or client installation required.

| Choose a room | Participants | Where the data goes |
| --- | --- | --- |
| **Relay chat** for messages, files and calls | Up to 6, including the host | Choose an online contact for messages, links, attachments or a private call. The server keeps messages in memory and files on disk temporarily. Room calls are open to members who choose to join. |
| **Direct transfer** for files only | 2 devices | The browsers use a WebSocket for signaling. WebRTC carries the file between browsers. A failed connection never switches to relay automatically. |

One Linux container serves the web UI and runs the Go backend with embedded SQLite. The interface supports English, Chinese, French, Japanese and Russian, with light and dark themes.

[Quick start](#quick-start) · [Calls](#voice-and-video-calls) · [Limits](#default-limits) · [Quota](#monthly-traffic-settings) · [Compose](#docker-compose) · [Storage](#storage-and-backups) · [HTTPS](#https-deployment) · [Development](#development) · [Changes](CHANGELOG.md)

## Quick start

Demo:https://transfer.13146780.xyz/

Run these commands in a Bash shell on a host with Docker. The image supports Linux `amd64` and `arm64`. On Windows, use Docker Desktop in Linux container mode.

```sh
docker pull wkcv5/quick-delivery:latest
docker run -d --name file-transfer --restart unless-stopped \
  -p 127.0.0.1:18088:8080 \
  -v transfer-state:/data/state -v transfer-relay:/data/relay \
  --read-only --tmpfs /tmp:size=8m,mode=1777 \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 256m --pids-limit 100 \
  wkcv5/quick-delivery:latest
```

<details>
<summary>PowerShell commands</summary>

```powershell
docker pull wkcv5/quick-delivery:latest
docker run -d --name file-transfer --restart unless-stopped -p 127.0.0.1:18088:8080 -v transfer-state:/data/state -v transfer-relay:/data/relay --read-only --tmpfs /tmp:size=8m,mode=1777 --cap-drop ALL --security-opt no-new-privileges --memory 256m --pids-limit 100 wkcv5/quick-delivery:latest
```

</details>

1. Open [the app](http://127.0.0.1:18088/en/) on the Docker host. The [health check](http://127.0.0.1:18088/healthz) should return `{"ok":true}`.
2. Create a relay room. Open a private window or a second browser, join with the code and password, then send a small file.
3. To stop and resume the same container, use `docker stop file-transfer` and `docker start file-transfer`. Active rooms end on restart.

> [!IMPORTANT]
> The example listens on the host's loopback address. To join from a phone or another machine, set up [HTTPS](#https-deployment) first. Room members can view the room password. Choose a unique one and send it separately from the invite.

Use `wkcv5/quick-delivery:1.11.0` in both commands to pin this release. To change the local port to `18188`, replace the port option with `-p 127.0.0.1:18188:8080 -e APP_PORT=18188`.

## Voice and video calls

Choose **Chat** during any call to send messages and files to a selected online contact. Closing the chat panel returns you to the call.

Calls require a secure browser context. Open a relay chat room over HTTPS or use the loopback address in the quick start for local testing. Allow microphone access for audio and camera access for video.

- **Private call.** Select an online contact in chat, choose voice or video and wait for the other person to accept.
- **Room call.** Any member can start a full-screen voice or video call alone. Other members join when ready. The layout adapts to one through six participants.
- **During a call.** Mute your microphone, switch the camera on or off, minimize the call to chat or leave. Closing the room or reaching its expiry ends the call.

Quick Delivery does not record calls. WebRTC connections can reveal your IP address to other participants. In a six-person call, each browser can send media to five peers in a mesh. Switch off video if upload bandwidth is limited. Calls prefer direct P2P connections and automatically fall back to the configured TURN relay when direct paths fail, with ICE restart recovery on connection drops. For mobile or symmetric NAT networks, configure [TURN](#stun-and-turn) so that fallback has a relay to use.

## Default limits

A new state volume starts with these limits. A reused database can override some defaults. MB, GB and TB use decimal units.

| Resource | Limit | What happens |
| --- | --- | --- |
| Relay uploads | **40 MB per file**, **80 MB per room** | Pending uploads reserve space. Remove old files, wait for expiry or use direct transfer. |
| Relay retention | Up to **10 minutes** after upload | Files disappear earlier if the room closes. |
| Direct transfer | **40 MB per file** when the receiver buffers in memory | A browser that can stream to disk with `showSaveFilePicker` can receive larger files. Both devices must stay connected. |
| Rooms | 10 minutes by default, adjustable from 1 to 60 | An empty room closes after 5 minutes. Each browser can own one active room. The creator's place stays reserved while offline. |
| Site storage | 20 GB across files, reserved uploads and chat | The relay filesystem must also keep 5 GB of free space. |
| Monthly relay traffic | **2 TB**, resets on the 1st at 00:00 UTC+8 | At 80%, the relay limits drop to **5 MB per file** and **10 MB per room**. At 100%, the service closes all active rooms, including direct rooms, and blocks new rooms until reset. |

Relay speed depends on the network and server capacity. File size, storage and request limits still apply.

An upload of 10 MB followed by one complete download counts as about 20 MB. The service reserves twice the file size on upload request. Previews, retries and repeated downloads can add traffic. Your hosting provider may measure usage differently.

<details>
<summary>File counts, invitations, chat history and request limits</summary>

| Resource | Default |
| --- | --- |
| File count | 128 relay files per room and 2,048 site-wide, including pending uploads. Select up to 20 files at once. A direct receiver can accept 3 concurrently. |
| Invitations | Codes contain upper- and lowercase letters and digits. They are case-sensitive. Nicknames are at most 32 characters. Passwords require at least 8 characters, at most 1,024 UTF-8 bytes and a non-whitespace character. |
| Chat | 8,192 UTF-8 bytes per message. A room keeps up to 100 messages or 64 KiB including nicknames, dropping the oldest messages first. Each member can send 50 messages per minute. |
| Connections | 256 rooms and 256 WebSocket connections site-wide. |
| Requests per minute | Per IP, 18 room creations and 30 join attempts. Per member, 25 relay upload requests and 30 download requests. |

</details>

## Monthly traffic settings

Set the following values in the private `.env` file beside [compose.yaml](compose.yaml). With `docker run`, pass each setting as `-e NAME=value` before the image name. Both settings apply to new and existing state volumes.

```dotenv
APP_MONTHLY_TRAFFIC_GB=2000
APP_TRAFFIC_RESET_DAY=1
```

- `APP_MONTHLY_TRAFFIC_GB` counts relay uploads and downloads together. Enter a whole number from 1 to 9,000,000 in decimal GB. With `500`, the relay limits drop at 400 GB. At 500 GB, all rooms close and new rooms stay blocked until reset. Direct file transfers and calls do not count toward this budget.
- `APP_TRAFFIC_RESET_DAY` accepts 1 through 31. The reset runs at midnight UTC+8. A day beyond the end of a month falls on that month's last day.

**Upgrading or changing the quota.** Finish transfers and calls, [back up the state directory](#storage-and-backups) and keep the same volume mounts. Update the Compose file and image together. Run `docker compose config --quiet` and `docker compose up -d --wait app` after pulling or building the image. A plain container restart does not reload environment changes.

The service counts existing usage against the new budget. If you set the budget at or below current usage, new rooms stay blocked until reset. Changing the reset day keeps current usage until the next configured reset and preserves previous cycles. The default reset day changes from the 4th to the 1st on upgrade. Set `APP_TRAFFIC_RESET_DAY=4` to keep the old schedule.

## Small servers and NAS devices

Use the prebuilt image to avoid compiling on a small machine. There is no separate database, Go or Node.js service to run.

- **CPU and memory.** Allow room for Docker and the OS. Check CPU, memory and network usage under your expected load. Group video also uses each participant's device and uplink.
- **Disk.** Leave 5 GB free plus space for the files being uploaded. The service does not preallocate 20 GB. Direct transfer saves relay disk space.
- **Runtime.** Compose caps memory at 256 MiB and processes at 100. The Go runtime targets 160 MiB. There is no default CPU cap. Watch usage with `docker stats`. Run one instance per dataset.

## Docker Compose

Choose one deployment method. The following commands use [compose.yaml](compose.yaml) from the repository. Start in a fresh directory with the source files, or clone them with Git.

```sh
git clone https://github.com/zhsi7/quick-delivery.git transfer
cd transfer
```

**Run the published image.** Copy [.env.example](.env.example) to `.env`. Set `APP_IMAGE=wkcv5/quick-delivery:1.11.0`. The Compose file disables automatic pulls, so pull the image explicitly.

```sh
docker compose config --quiet
docker compose pull --policy always app
docker compose up -d --no-build --wait
docker compose ps
```

**Build from source.** Leave `APP_IMAGE` empty. The first build needs network access for base images and dependencies. Building with a published tag in `APP_IMAGE` would overwrite that tag locally.

```sh
docker compose config --quiet
docker compose up -d --build --wait
docker compose ps
```

Both options use [the same local port](http://127.0.0.1:18088/en/). Change `APP_PORT` in `.env` if needed. Check the logs with `docker compose logs --tail 80 app`. Run `docker compose down` to remove the container and keep the named volumes. Adding `-v` deletes the project's named volumes.

## Storage and backups

| Container path | `docker run` volume | Compose volume key | Contents |
| --- | --- | --- | --- |
| `/data/state` | `transfer-state` | `state` | SQLite `app.db`, created at first start. Preferences, traffic accounting and settlement records survive restarts. |
| `/data/relay` | `transfer-relay` | `relay` | Temporary uploads. The service removes these on expiry, room closure or restart. Keep other files out of this directory. |

Named volumes work without creating host directories. Compose normally prefixes volume names with the project name. Switching deployment methods or mount paths does not migrate data. Check the actual volumes first. Never point both mounts at the same directory or share a database between running instances.

**Back up the state directory.** Let users finish downloading, stop the service and copy the entire directory, including any `app.db-wal` and `app.db-shm` files. Rooms, messages and relay files cannot be restored by restarting the service.

<details>
<summary>Use host directories on Linux or Windows</summary>

Start with two dedicated, empty directories. Set these values in the private `.env` file next to `compose.yaml`. Relative paths resolve from the Compose directory.

```dotenv
STATE_DIR=./data/state
RELAY_DIR=./data/relay
```

On Linux, the image runs as `10001:10001`. The default `APP_DATA_PERMISSIONS=private` sets both directories to mode `0700`.

```sh
sudo install -d -o 10001 -g 10001 -m 0700 ./data/state ./data/relay
```

On Windows, create the directories in PowerShell. Restrict access using the host's filesystem permissions, then set `APP_DATA_PERMISSIONS=host` in `.env`. The service still checks that it can create and delete files in each directory.

```powershell
New-Item -ItemType Directory -Force -Path .\data\state,.\data\relay
```

</details>

## HTTPS deployment

1. Point your hostnames at the server and obtain a TLS certificate covering each name. Keep the application port private.
2. In `.env`, set `APP_MODE=production` and supply `APP_ORIGINS`. List the HTTPS origins you control, separated by commas, with the scheme and no trailing slash, path or query. Keep development mode local.
3. Start the service with Compose. Check `http://127.0.0.1:18088/healthz` on the host.
4. Adapt [nginx.conf](nginx.conf) as a site configuration inside the `http` block of Nginx 1.25.1 or later. Replace the `_` in `server_name` and adjust the certificate paths and all upstream ports. The example assumes a host-level proxy. In a separate container, loopback points to the proxy itself. Use a private network to reach the application.
5. Run `nginx -t` before reloading Nginx. Test the home page, `/sitemap.xml` and room creation on each hostname. Confirm that `/api/socket` upgrades to WebSocket and that both devices can exchange files.

| Setting | When to change it |
| --- | --- |
| `APP_PORT` | Host port for Compose, default `18088`. The container listens on `8080`. |
| `APP_CANONICAL` | Defaults to the first origin. For production, choose a listed origin for public pages and the sitemap. |
| `APP_TRUSTED_PROXY_IPS` | List only the IP addresses of the immediate proxies that reach the app. Check the address seen through Docker's bridge. The proxy must overwrite incoming `X-Real-IP`. |
| `APP_SITE_DOMAIN` | Leave empty for independent sites. With exactly two direct HTTPS subdomains of a trusted parent and no explicit ports, setting the parent shares only the room creation allowance. Visitor identities remain host-specific. |

## STUN and TURN

Voice and video calls use `iceTransportPolicy: "all"`. Browsers try direct `host` and `srflx` candidates first and only send media through a TURN relay when direct candidate pairs cannot connect. If a connection drops or fails, the caller performs an ICE restart (fresh offer/answer and candidates) to recover.

| Setting | Purpose |
| --- | --- |
| `APP_STUN_SERVER` | Optional custom public STUN endpoint (`host:port` or `[IPv6]:port`, no scheme or credentials). When empty, calls use `stun.cloudflare.com:3478` by default. Direct file transfer pages only enable STUN when this setting is explicitly provided. |
| `APP_TURN_URLS` | Optional comma-separated TURN endpoints for calls only. Combine UDP, TCP and TLS endpoints for best reachability, such as `turn:turn.example.com:3478?transport=udp,turn:turn.example.com:3478?transport=tcp,turns:turn.example.com:5349?transport=tcp` (up to 8 URLs). |
| `APP_TURN_SECRET` | Set together with `APP_TURN_URLS`. Use the same private random secret of at least 24 bytes as your coturn `static-auth-secret`. |

TURN is strongly recommended on mobile carrier networks and symmetric NAT, where STUN-only calls often cannot connect. Set these options in `.env` and recreate the container to apply them.

To run your own coturn relay on a public server, enable `use-auth-secret` and set `static-auth-secret` to the exact `APP_TURN_SECRET` string. A minimal `turnserver.conf` looks like this (replace the IPs, realm and certificate paths with your own):

```ini
listening-port=3478
tls-listening-port=5349
min-port=49152
max-port=49252
realm=turn.example.com
use-auth-secret
static-auth-secret=replace-with-your-private-random-secret-48chars
fingerprint
external-ip=203.0.113.10
cert=/path/to/fullchain.pem
pkey=/path/to/privkey.pem
```

If the server sits behind 1:1 NAT (for example, a cloud VM whose network card has a private IP), use `external-ip=<public-ip>/<private-ip>` so relay candidates advertise the public IP. Allow UDP and TCP `3478`, TCP `5349` when using `turns:`, and UDP `49152-49252` in both the cloud security group and the host firewall.

Only authenticated relay room members receive temporary per-member TURN credentials derived with HMAC-SHA1. The shared secret never leaves the server and is never embedded in images or client code. TURN media bytes are handled by your coturn process and are not metered against the app's file transfer quota, but your server's bandwidth charges apply. Your TURN provider may charge separately for relayed media.

Direct file transfers never use TURN. If a firewall or NAT prevents direct file pairing, create a relay chat room to transfer the file within the relay limits.

## Development

The [Go server](server/) uses the standard HTTP library, `coder/websocket` and `modernc.org/sqlite`. The [web client](web/) uses TypeScript, Vite, Motion, QRCode and browser WebRTC. The [Dockerfile](Dockerfile) embeds the built UI in one non-root executable.

| To change | Start here | Check as well |
| --- | --- | --- |
| File size, room storage or disk reserve | [main.go](server/main.go), [ledger.go](server/ledger.go), [relay.go](server/relay.go) | Keep the file cap within the room cap. Review `client_max_body_size` and proxy timeouts. |
| Monthly quota and reset day | [.env.example](.env.example), [compose.yaml](compose.yaml) | Change the [environment settings](#monthly-traffic-settings) without rebuilding. |
| Accounting and the 80% threshold | [billing.go](server/billing.go), [ledger.go](server/ledger.go) | Run [billing tests](server/billing_test.go) for changes to reservations, resets and migrations. |
| Room size, lifetime, chat and throttling | [rooms.go](server/rooms.go) | Client options, server validation and room tests |
| Direct saving and memory limits | [direct.ts](web/src/direct.ts), [main.ts](web/src/main.ts) | Save permissions, mobile memory use and interrupted connections |
| Layout and translations | [index.html](web/index.html), [content.json](web/content.json), [style.css](web/src/style.css) | Use matching keys in all five languages. Update limit text and test narrow screens. |

From the repository root on Linux, use Go 1.26, a C compiler for the race detector and Node.js 24.

```sh
go vet ./...
go test -count=1 -race ./...
(cd web && npm ci --ignore-scripts --no-audit --no-fund && npm run build)
go test -tags bundled ./...
```

To try a local change, start with empty test volumes, leave `APP_IMAGE` empty and set `APP_PORT=18188` in a separate checkout's `.env`.

```sh
docker compose -p transfer-dev up -d --build --wait
```

Open [the test instance](http://127.0.0.1:18188/en/). Check the exact size limit and one byte over it, two-device transfers, recipient permissions, room cleanup and accounting after restart. Test migrations separately on a copy of the state volume. Try private calls and room calls on separate devices. Verify that members opt in and that closing the room ends the call. There is no admin endpoint for changing quotas. Stop the test with `docker compose -p transfer-dev down`.

Keep `.env` files, credentials, certificates, databases, user uploads, logs, backups and image archives out of version control. Retain the [MIT notice](LICENSE) when redistributing. The image includes third-party notices in `/usr/share/licenses/`.
