# deploy

Deployment manifests, process management units, reverse proxy configurations, fleet orchestration, and Zero-RAM monitoring.

## Purpose

Owns operational infrastructure contracts, daemon configurations, security hardening for reverse proxies, multi-tenant fleet orchestration, and lightweight health watchdog monitoring.

## Ownership

- `deploy/nginx/` — Production Nginx reverse proxy configuration (`sitecraft.conf`) with Brotli, SSL, security headers, and WebSocket routing.
- `deploy/systemd/` — Systemd service units:
  - `sitecraft.service` — Single-tenant service with `ExecReload=/bin/kill -HUP $MAINPID` for zero-downtime reload.
  - `sitecraft@.service` — Multi-tenant template service for isolated fleet instances (`systemctl reload sitecraft@<site_id>`).
- `deploy/podman/` — Rootless Podman Quadlet container unit (`sitecraft.container`) and deployment guides.
- `deploy/monitoring/` — Zero-RAM watchdog script (`watchdog.sh`) and environment configuration (`.watchdog.env.example`).
- Root deployment assets:
  - `fleet.sh` & `scripts/fleet/` (`common.sh`, `cmd_instance.sh`, `cmd_snapshot.sh`, `cmd_podman.sh`, `cmd_update.sh`) — Thin Bash wrappers over the unified Go CLI (`internal/cli/`: `sitecraft admin set-password`, `sitecraft backup`, `sitecraft init`, `sitecraft fleet create|start|stop|restart|list|status|update|rollback|backup|export|caddyfile`) plus two-stage engine compilation and Podman orchestration.
  - `init-project.sh` — Interactive initializer compiling templ/CSS/Go binary and delegating preset + bcrypt admin password setup to `sitecraft init --non-interactive --admin-pass-stdin`.
  - `Caddyfile` — Automatic TLS reverse proxy configuration (also generated per fleet via `sitecraft fleet caddyfile`).
  - `Containerfile`, `compose.yaml` (and compatibility `Dockerfile`, `docker-compose.yml`) — Rootless OCI container definitions for Podman (runtime stage includes optional `libwebp-tools` for `cwebp` sidecars while keeping the Go binary `CGO=0`).

## Local Contracts

- Single binary runtime: compiled binary runs autonomously with an embedded SQLite database in WAL mode.
- Non-root user: systemd, Podman Quadlet, and container services must run under an unprivileged `sitecraft` user (UID/GID 10001).
- Podman Rootless OCI: persistent volumes must be mounted with SELinux label flags (`:Z`) pointing to `/data`.
- Reverse proxy headers: must forward `X-Real-IP`, `X-Forwarded-For`, `X-Forwarded-Proto`, and support HTTP upgrade for WebSocket / SSE (`/api/realtime`, chat widget).
- Zero-RAM watchdog: `watchdog.sh` runs as a cron job, checks HTTP endpoints (`/health`) and resource thresholds, and alerts via Telegram without persistent background daemon memory consumption.
- Safe Deploy & Fleet Hot-Reload (Feature 6):
  - Two-stage build: compile new binary -> run pre-flight `--test-config` -> atomic replacement (`mv sitecraft.new sitecraft`) -> graceful reload via `SIGHUP` / `systemctl reload`.
  - Mandatory DB snapshots: automatic SQLite snapshot (`.backup`) before any instance update stored in `fleet_sites/<site_id>/data/snapshots/`.
  - Automatic & Manual Rollback: `./fleet.sh rollback <site_id>` reverts database and binary in 1 command if health checks fail.
  - Expand/Contract schema pattern: all database migrations in goose must remain backward-compatible during rollbacks.

## Work Guidance

- Verify shell syntax with `bash -n` on all `.sh` scripts before committing changes.
- Ensure `fleet.sh` and `scripts/fleet/*.sh` commands (`start`, `stop`, `restart`, `update`, `rollback`, `status`, `backup`, `podman-up`, `podman-down`) remain idempotent and preserve SQLite database files.
- Nginx and Caddy configs must enforce TLS 1.2+, HSTS, X-Content-Type-Options, frame options, and Permissions-Policy (`deploy/nginx/sitecraft.conf` also sets `server_tokens off` and `client_max_body_size 50M` to match WXR import limits; `Caddyfile` and `RenderCaddyfile` strip `Server`).
- Production systemd units (`sitecraft.service`, `sitecraft@.service`), `RenderSystemdUnit`, and Podman Quadlet (`sitecraft.container`) must set `APP_ENV=production` so Secure cookies, required `SITECRAFT_SECRET_KEY`, and disabled default passwords stay active.

## Verification & Future Roadmap

- Shell & container validation: `mise run sh:lint`, `mise run container:lint`, and `mise run container:scan`
- Direct syntax validation: `bash -n deploy/monitoring/watchdog.sh fleet.sh init-project.sh scripts/fleet/*.sh`
- Future DevOps Quality Gates (Backlog):
  - `ansible-lint` — static analysis and idempotency verification of Ansible playbooks and roles for host and fleet configuration.
  - `kubeconform` — schema-based validation of Kubernetes manifests and CRDs in CI/CD before deployment.

## Child DOX Index

None.
