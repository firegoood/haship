<div align="center">

<img src="docs/img/logo.svg" alt="Hashem" width="112">

# Hashem Panel

**Reverse tunnels from an Iran server to foreign servers; build, monitor and repair them from one web panel.**

</div>

[🇬🇧 English](README.md) | [🇮🇷 فارسی](README.fa.md)

[![Latest Release](https://img.shields.io/github/release/firegoood/haship?display_name=tag)](https://github.com/firegoood/haship/releases/latest)
[![CI](https://github.com/firegoood/haship/actions/workflows/ci.yml/badge.svg)](https://github.com/firegoood/haship/actions/workflows/ci.yml)
[![Platform](https://img.shields.io/badge/linux-amd64%20%7C%20arm64-blue)](#requirements)
[![License](https://img.shields.io/badge/license-proprietary-1e293b)](LICENSE)

```bash
bash <(curl -fsSL https://raw.githubusercontent.com/firegoood/haship/main/install.sh)
```

[Quick install](#quick-install) · [Tunnel engines](#tunnel-engines) · [Features](#features) · [CLI](#command-line) · [Docs](#documentation) · [فارسی](README.fa.md)

---

## Why Hashem

- **One install for both sides.** The same panel is installed on the Iran server and on every foreign server. Configure the Iran side, copy one bundle, and paste it on the foreign side.
- **Whichever path is open.** Six tunnel engines and four GRE encapsulations, plus a route test that says *before* creating the tunnel which path passes.
- **It keeps itself up.** Per-link health checks, a carrier swap that rolls back if it fails, Watchdog, and Autopilot that moves a down tunnel to a carrier that works.
- **Many servers in one place.** One central panel manages all servers; a node only needs a small core, not the full panel.

## How it works

The **Iran server** owns the public ports users connect to. Your services (for example an Xray panel) run on each **foreign server** and reach the Iran server through a tunnel. More foreign servers are added from the **Setup** tab, or several are placed behind one port with Cluster.

## Tunnel engines

| Engine | How it runs | When to choose it |
| --- | --- | --- |
| **GRE + FRP** | FRP over a GRE link (tcp, kcp, quic, websocket, wss) | Default; most features and free |
| **Backhaul** | With or without GRE (tcpmux, ws, wss, udp, …) | When GRE is blocked or you want Backhaul transports |
| **Xray** | VLESS with Reality, XHTTP, gRPC, mKCP or CDN | When traffic must look like normal HTTPS |
| **Bagher** | FRP inside several SSH connections | When only SSH gets through |
| **Spoof** | UDP pipe with a spoofed source IP and WireGuard on top | When the firewall only allows whitelisted IPs |

A GRE link has four encapsulations: **direct** (IP protocol 47), **WSS** (TLS on the web port), **6to4** (protocol 41) and **4in6** (over IPv6). Not sure what passes? The **route test** tries every transport between the two servers before you choose. Details: [Choosing a tunnel](docs/ENGINES.md).

## Features

**Reliability**
- **One health model** for the dashboard, header, node map and all cards, with per-link latency and webhook or Telegram alerts when a tunnel's state changes.
- **Carrier swap** from either server: both sides switch together and both roll back if the new carrier does not connect within 45 seconds.
- **Autopilot** (Pro): a tunnel that stays down is route-tested and moved on both servers to the fastest working carrier, within limits you set. [Guide](docs/AUTOPILOT.fa.md)
- **Telegram bot** (Pro): status, restart, Watchdog, Autopilot, customers, backups, updates and any other panel API request from one private Telegram chat, only for accounts you pair. [Guide](docs/TELEGRAM_BOT.fa.md)
- **Watchdog** restarts only what is actually broken and never touches a healthy tunnel.

**Multi-server**
- **Nodes:** add a server with one line or SSH, open any server's pages from the center, build a tunnel between two servers from one page, and update, back up and alert all of them in one place. [Guide](docs/NODES.fa.md)
- **Node core:** a node can run `hashem-node`, the same program without the web page; switch between the core and the full panel at any time.
- **Node map:** every server in its own column and tunnels as health-coloured lines, with each tunnel's carrier and live CPU, RAM, disk and traffic.
- **Cluster:** several foreign servers behind one Iran port (failover, balance, sticky, lowest latency, lowest connections), Iran hub failover, one foreign server serving several Iran hubs, and DNS failover. [Guide](docs/CLUSTER.fa.md)

**Visibility and analysis**
- **Route test and benchmark:** every transport and carrier is measured and scored, and the best is applied with one click; also between any two servers from the Nodes page.
- **Diagnostics** (Pro): reachability that separates a filtered port from a filtered IP, clock skew between servers, hop-by-hop path, stability test with charts, all-port forward test and scheduled history.
- **Customers** (Pro): sell tunnels with day, volume and speed plans; when a plan ends, the customer's tunnels are cut. [Guide](docs/CUSTOMERS.fa.md)

**Maintenance and security**
- **Reversible updates:** stable and dev channels, SHA-256 verified downloads, automatic rollback if a new version fails to come up, and FRP kept at its pinned version during updates.
- **Encrypted backups**, a performance profile sized to the server's RAM, and quick repair.
- **Secure panel:** argon2id password hashing, CSRF protection, optional two-factor login, audit log, and a web terminal that is off by default.
- **Everything from SSH too:** the `hashem` command opens a terminal UI with the same menus as the panel.

## Quick install

Run the install command above on **both** servers, then:

1. **Iran server:** choose `1`, pick the tunnel and ports, and copy the bundle it prints (`hsh1_…`).
2. **Foreign server:** choose `2` and paste the bundle.
3. **Open the panel** at the address printed at the end of the install (`http://<server-ip>:7777/<secret>`).

Lost the address? `hashem show-panel-url`. Need a new password? `hashem reset-password`. Have a central panel? The **Nodes** page gives one line that installs the node core on a new server and joins it to the center. Reading the installer before running it, or pinning its version: [Installing safely](docs/OPERATIONS.md#installing-safely).

> [!IMPORTANT]
> The panel listens on HTTP under a long random path by default. Before exposing it to the internet, enable TLS with `hashem tls issue <domain>` or put a reverse proxy in front of it ([Secure deployment](docs/DEPLOYMENT.md)).

## Command line

| Command | What it does |
| --- | --- |
| `hashem` | Terminal UI with the same menus as the panel |
| `hashem status` · `hashem logs` · `hashem restart` | Tunnel status, logs, restart |
| `hashem doctor [fix]` | Latency, jitter, MTU and speed; `fix` runs quick repair |
| `hashem carrier status\|next` · `hashem autopilot on\|off` | Carrier switching and Autopilot |
| `hashem update` · `hashem update-channel stable\|dev` | Update script, panel and FRP |
| `hashem backup now` · `hashem backup restore <file>` | Encrypted backups |
| `hashem tls issue <domain>` · `hashem settings` | HTTPS and panel settings |
| `hashem node-join <code>` · `hashem panel status\|install\|remove` | Join a center; switch between node core and panel |
| `hashem join-hub --bundle …` · `hashem cluster status` | Cluster: serve several Iran hubs, pools |

`hashem --help` lists every command. Reference: [Operations](docs/OPERATIONS.md).

## Requirements

- Linux with systemd, `amd64` or `arm64` (developed on Ubuntu), and root access on both servers. The installer brings in the needed packages.
- Both servers need access to GitHub (or a mirror of this fork) for installs and updates. If GitHub is blocked (usually the Iran server), download this fork's `install.sh` from a reachable mirror and set `HASHEM_INSTALL_URLS` to a fork-hosted `hashem.sh` URL, for example `HASHEM_INSTALL_URLS="https://mirror.example/firegoood/haship/main/hashem.sh" bash install.sh`; use `HASHEM_SHA256=<sha256>` to pin the exact script. Do not run upstream's `https://pdnczone.com/dl/hashem/install.sh`: it installs the upstream `pdnczone/hashem-panel` channel, while this fork's panel updates from `firegoood/haship`.
- Between the two servers, keep open whatever your tunnel needs:

| Tunnel or encapsulation | Open |
| --- | --- |
| Direct GRE · 4in6 | IP protocol 47 (over IPv4 · over IPv6) |
| 6to4 | IP protocol 41 |
| WSS encapsulation | TCP `8443` (default) |
| FRP · Backhaul · Xray | The control port you choose (UDP too for kcp, quic and udp) |
| Panel | TCP `7777`, or `7443` after HTTPS is enabled |

## Hashem Pro

Free: the panel, updates and one GRE + FRP tunnel. A **Pro license** unlocks more tunnels, Backhaul, Xray, Bagher, Spoof, IPv6 GRE forward, limits, Cluster, Autopilot, path test, diagnostics, performance tuning, Watchdog, benchmark and the Telegram bot; one Pro license unlocks every Pro feature, including ones added later. When a license expires, its tunnels stop until a new license is activated. Buy a license: [pdnczone.com](https://pdnczone.com).

## Documentation

| | |
| --- | --- |
| **Start here** | [Choosing a tunnel](docs/ENGINES.md) · [Operations and troubleshooting](docs/OPERATIONS.md) · [Secure deployment](docs/DEPLOYMENT.md) |
| **Guides** | [Nodes](docs/NODES.fa.md) · [Autopilot](docs/AUTOPILOT.fa.md) · [Telegram bot](docs/TELEGRAM_BOT.fa.md) · [Cluster](docs/CLUSTER.fa.md) · [Cluster tutorial](docs/CLUSTER_TUTORIAL.fa.md) · [Customers](docs/CUSTOMERS.fa.md) · [Xray tunnel](docs/XRAY_TUNNEL.fa.md) · [IPv6](docs/IPV6.fa.md) · [FRP transports](docs/FRP_TUNNELS_GUIDE.md) |
| **Reference** | [API](docs/API.md) · [Error codes](docs/ERROR_CODES.md) · [CHANGELOG](CHANGELOG.md) |
| **Project** | [Contributing](CONTRIBUTING.md) · [Development](docs/dev/DEVELOPMENT.md) · [Security](SECURITY.md) |

## About this fork

This repository is the **firegoood/haship** fork of [pdnczone/hashem-panel](https://github.com/pdnczone/hashem-panel). It keeps the upstream project and its license terms, carries local panel-side customizations and fixes (including the panel side of v3.4.1 features such as dial speed testing), and builds releases from this fork. `releaseRepo` in the panel and the installer/updater URLs therefore point to `firegoood/haship` by default; pass `-ldflags "-X main.releaseRepo=<owner>/<repo>"` to build against another repository.

## Contributing and license

Issues and pull requests are welcome; read [CONTRIBUTING.md](CONTRIBUTING.md) and start from the `dev` branch. Report security issues privately ([SECURITY.md](SECURITY.md)).

Hashem is made by **[pdnczone](https://github.com/pdnczone)**. © pdnczone, all rights reserved (see [LICENSE](LICENSE)): copying, modifying or redistributing the source requires the author's permission. Versions released before 2026-12-11 remain available under [AGPL-3.0](https://www.gnu.org/licenses/agpl-3.0.html) to anyone who already has them. Pro features require a license from the author.
