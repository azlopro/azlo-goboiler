<div align="center">

# 🚀 Azlo Go Template

### Production-Ready SaaS Starter Kit

*Built for speed, security, and scalability*

[![Go Version](https://img.shields.io/badge/Go-1.27-00ADD8?style=for-the-badge&logo=go)](https://go.dev/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18-316192?style=for-the-badge&logo=postgresql)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-8-DC382D?style=for-the-badge&logo=redis)](https://redis.io/)
[![Podman](https://img.shields.io/badge/Podman-Rootless-892CA0?style=for-the-badge&logo=podman)](https://podman.io/)
[![License](https://img.shields.io/badge/License-MIT-green?style=for-the-badge)](LICENSE)

[Features](#-features) • [Quick Start](#-quick-start) • [Architecture](#-architecture) • [Documentation](#-documentation) • [Deploy](#-deployment)

---

### Free Resource by [Azlo.pro](https://www.azlo.pro/en/)

*I help businesses build custom automation workflows and high-performance backends. This template is provided free to the community to help you ship your MVP faster.*

</div>

---

## ✨ Features

### 🔐 **Security First**
- **JWT Authentication** - Secure, stateless auth with HTTP-only cookies
- **Redis-Backed Rate Limiting** - Protect against abuse with distributed rate limiting
- **Strict Security Headers** - CSP, HSTS, X-Frame-Options, and more
- **Post-Quantum TLS** - Browsers that support it get a key exchange made to resist quantum computers
- **Container Secrets** - No plain-text credentials in containers
- **Private Logs** - Searches, passwords and emails are kept out, and logs are deleted after 30 days
- **Activity Log** - Who changed what, which the app cannot edit afterwards
- **Roles and Locations** - Admins see only their own locations, checked in the database on every request

### 👁️ **Full Observability Stack**
Pre-configured **LGTM Stack** (Loki, Grafana, Tempo, Prometheus):
- 📊 **Metrics** - Real-time system and application metrics
- 📝 **Logs** - Centralized log aggregation and search
- 🔍 **Traces** - Distributed tracing across services
- 📈 **Dashboards** - Pre-built Grafana dashboards
- 🔔 **Alerts** - When the API is down, logins are being guessed, the disk fills up and more, also by email

### 🐳 **Production Ready**
- **Multi-Stage Builds** - Optimized images using Distroless
- **Non-Root Containers** - Security-hardened runtime environment
- **Health Checks** - Automated container health monitoring
- **Graceful Shutdown** - Clean service termination and resource cleanup

### ⚡ **High Performance**
- **Go 1.27** - Latest Go runtime with improved performance
- **pgx Connection Pooling** - Optimized PostgreSQL connections
- **Redis Caching** - Fast, distributed caching layer
- **Efficient Resource Usage** - Minimal memory footprint

### 📱 **Modern UI**
- **Light and Dark** - Follows the system setting, on phones and desktops
- **Admin Pages** - Manage users, roles, locations and invites, with a search across all settings
- **Local Time** - Danish by default, and follows summer and winter time by itself
- **Easy to Rebrand** - Name, colours and logo each live in one place
- **Vanilla JS** - No frameworks, no build step and nothing loaded from other sites

---

## 🛠️ Tech Stack

<table>
<tr>
<td align="center" width="25%">
<img src="https://go.dev/images/gophers/ladder.svg" width="60"><br>
<b>Backend</b><br>
Go (Golang)
</td>
<td align="center" width="25%">
<img src="https://www.postgresql.org/media/img/about/press/elephant.png" width="60"><br>
<b>Database</b><br>
PostgreSQL 18
</td>
<td align="center" width="25%">
<img src="https://logo.svgcdn.com/logos/redis.svg" width="60"><br>
<b>Cache</b><br>
Redis 8
</td>
<td align="center" width="25%">
<img src="https://logo.svgcdn.com/logos/nginx.svg" width="60"><br>
<b>Proxy</b><br>
Nginx
</td>
</tr>
<tr>
<td align="center" width="25%">
<img src="https://logo.svgcdn.com/logos/grafana.svg" width="60"><br>
<b>Visualization</b><br>
Grafana
</td>
<td align="center" width="25%">
<img src="https://logo.svgcdn.com/logos/prometheus.svg" width="60"><br>
<b>Metrics</b><br>
Prometheus
</td>
<td align="center" width="25%">
<img src="https://grafana.com/static/img/logos/logo-loki.svg" width="60"><br>
<b>Logs</b><br>
Loki
</td>
<td align="center" width="25%">
<img src="https://grafana.com/static/assets/img/logos/grafana-tempo.svg" width="60"><br>
<b>Tracing</b><br>
Tempo
</td>
</tr>
</table>

---

## 🚀 Quick Start

### Prerequisites

Ensure you have the following installed:

- **Podman** 5 or newer, and **podman-compose**
- **Make** (optional, but recommended)
- **OpenSSL** (usually pre-installed on Linux/Mac/Git Bash)

### Installation

```bash
# 1. Clone the repository
git clone https://github.com/nibbabob/azlo-goboiler.git
cd azlo-goboiler

# 2. Configure environment
cp .env.example .env   # then set APP_SECRET, e.g. to: openssl rand -hex 32

# 3. Generate SSL certificates
./scripts/generate-certs.sh

# 4. Start the stack
podman-compose up -d --build

# Run all tests against a temporary database
make test
```

### Access Your Application

| Service | URL | Credentials |
|---------|-----|-------------|
| 🌐 **Web App** | `https://localhost:8443` | See below |
| 📊 **Grafana** | `http://localhost:3000` | admin / adminadmin |
| 📈 **Prometheus** | `http://localhost:9090` | - |
| 💚 **API Health** | `https://localhost:8443/health` (development only) | - |

**Default User Credentials** (Development):
- Username: `admin`
- Password: printed once in the API log on first start (`podman-compose logs api`), or set `DEFAULT_USER_PASSWORD` in `.env` first

> ⚠️ **Security Note**: Change the `APP_SECRET`, `POSTGRES_PASSWORD`, and `REDIS_PASSWORD` in your `.env` file for production deployments.

---

## 🏗️ Architecture

### Project Structure

```
azlo-goboiler/
├── api-service/              # Go API source code
│   ├── cmd/
│   │   ├── api/             # Main application entry point
│   │   └── healthcheck/     # Health check binary
│   ├── internal/
│   │   ├── config/          # Configuration management
│   │   ├── database/        # Database connection & migrations
│   │   ├── handlers/        # HTTP request handlers
│   │   ├── middleware/      # Auth, logging, rate limiting
│   │   ├── models/          # Data models
│   │   ├── repository/      # Database queries
│   │   ├── router/          # Route definitions
│   │   ├── telemetry/       # OpenTelemetry setup
│   │   └── validation/      # Input validation
│   └── Containerfile        # Multi-stage build definition
├── www/                      # Static frontend (HTML, JS, CSS)
├── nginx/                    # Reverse proxy configuration
├── grafana/                  # Dashboards and provisioning
├── prometheus/               # Metric scraping configuration
├── loki/                     # Log aggregation config
├── tempo/                    # Distributed tracing config
├── otel-collector/           # OpenTelemetry collector
├── certs/                    # SSL certificates (generated)
├── alloy/                    # Log collection config
├── compose.yml               # Development stack
├── quadlet/                  # Production stack, as systemd services
└── scripts/                  # Certificates, tests and production deploy
```

### System Architecture

```
┌─────────────────────────────────────────────────────────┐
│                    External Traffic                      │
└────────────────────────┬────────────────────────────────┘
                         │
                    ┌────▼────┐
                    │  Nginx  │  ← SSL Termination
                    │ (Proxy) │  ← Rate Limiting
                    └────┬────┘  ← Security Headers
                         │
        ┌────────────────┘
        │
   ┌────▼────┐     ┌───────────┐   ┌─────────┐
   │   Go    │────▶│PostgreSQL │   │  Redis  │
   │   API   │──┐  │    DB     │   │ Cache   │
   └────┬────┘  │  └───────────┘   └────▲────┘
        │       └───────────────────────┘
        │ OpenTelemetry
        │
   ┌────▼──────────────────────────────────┐
   │         Observability Stack           │
   │  ┌──────────┐  ┌──────────────────┐  │
   │  │Prometheus│  │  Loki (Logs)     │  │
   │  │(Metrics) │  │  Tempo (Traces)  │  │
   │  └────┬─────┘  └────┬─────────────┘  │
   │       └─────────────┼─────────────┐  │
   │                ┌────▼────┐        │  │
   │                │ Grafana │◀───────┘  │
   │                └─────────┘           │
   └───────────────────────────────────────┘
```

---

## 👥 Users and Roles

| | Superadmin | Admin | User |
|---|---|---|---|
| Sees | Everyone, at all locations | Users at their own locations | Only themselves |
| Creates, renames and deletes locations | ✅ | ❌ | ❌ |
| Changes roles | ✅ | ❌ | ❌ |
| Invites people | With any role, to any location | Users, to their own locations | ❌ |
| Opens or closes sign-up | ✅ | ❌ | ❌ |
| Moves users between locations | ✅ | Between their own | ❌ |
| Deactivates accounts | ✅ | Users who only belong to their own locations | ❌ |

Anyone can belong to several locations. New accounts are users without a location,
so only superadmins see them until they get one. The last superadmin cannot be removed.

Register an account on the site, then make it superadmin from the command line:

```bash
# Development
podman-compose exec api /app/main make-superadmin <username>

# Production, on the server
podman exec azlo-api-1 /app/main make-superadmin <username>
```

In development, the default `admin` user of a new database is already a superadmin.

- **Dates and times:** use `TIMESTAMPTZ` columns, which store UTC, and show them with `time()` and `date()`
  from `app.js`. "Today" in a query follows `TIME_ZONE`, summer and winter. Never add or subtract an hour yourself
- **Limit your own data to a location:** give the table a `location_id` and add the
  `seesLocation` condition from `api-service/internal/repository/access_repo.go` to its queries
- **Invite people:** Settings → Users → Invite someone. You get a link to send yourself, as the
  app sends no email. It works once, for 7 days, and stops if the inviter loses their access
- **Close registration:** Settings → Sign-up. `ALLOW_REGISTRATION` in `.env` is only the
  starting value, used until a superadmin changes the switch. Invites always work
- **Add a role:** add it to `Roles` in `api-service/internal/models/user.go` and to
  `ROLES` in `www/assets/app.js`, then protect its routes with `mw.RequireRole("editor")`

---

## 🎨 Make It Yours

| What | Where |
|------|-------|
| Name, menu and settings menu | top of `www/assets/app.js` |
| Language of dates, and time zone | `LOCALE` and `TIME_ZONE` at the top of `www/assets/app.js`, and `TIME_ZONE` in `.env` or `quadlet/` |
| Colours | top of `www/assets/style.css` |
| Icons | `www/assets/icons.svg` ([Phosphor](https://phosphoricons.com), MIT) |
| Fonts | `www/assets/fonts/`. Browsers keep them for 30 days, so give a changed font a new file name |
| What the settings search finds | `ENTRIES` in `www/assets/search.js` |
| Logo | `www/assets/logo.svg`, and the same shape in `mark()` in `app.js` |
| Start page | `www/index.html` and `www/assets/home.js` |

Design rules for the frontend are in `.claude/skills/frontend/SKILL.md`. Claude Code reads them by itself.

---

## 🔧 Development Workflow

### Adding a New Route

1. **Create Handler** - Add a new function in `api-service/internal/handlers/`
2. **Register Route** - Add it to `api-service/internal/router/router.go`
3. **Test** - Run `make test`, then rebuild the API

```bash
# Rebuild just the API service after code changes
podman-compose up -d --build api
```

### Database Changes

The API creates its tables when it starts, in `api-service/internal/database/database.go`.
Add your own there, written so they can run every time (`CREATE TABLE IF NOT EXISTS`,
`ADD COLUMN IF NOT EXISTS`). For larger projects, use a migration tool like
[golang-migrate](https://github.com/golang-migrate/migrate).

### Environment Variables

Key configuration options in `.env`:

```bash
# Application
APP_ENV=development           # or 'production'
APP_SECRET=your-secret-key   # Min 32 characters

# Database
POSTGRES_DB=apidb
POSTGRES_USER=apiuser
POSTGRES_PASSWORD=secure-password

# Redis
REDIS_PASSWORD=secure-password

# Decides which day something belongs to, with summer and winter time
TIME_ZONE=Europe/Copenhagen

# Monitoring
GRAFANA_PORT=3000
PROMETHEUS_PORT=9090
```

---

## 📦 Deployment

### Production Build

In production, each container is a systemd service, described in `quadlet/`:

- ✅ Runs as a normal Linux user. Nothing runs as root, and no container can control Podman
- ✅ systemd starts everything at boot and restarts what stops
- ✅ The API runs twice, and a deploy restarts one at a time, so the site stays up
- ✅ Passwords and the certificate's key are Podman secrets, not files in the containers
- ✅ Only ports 80 and 443 are open. Of the other containers, only Grafana can reach the internet, for alert emails

The server needs a Linux with systemd and Podman 5 or newer.

```bash
# Put the certificate for your domain in certs/cert.pem and certs/key.pem, then:
./scripts/deploy-prod.sh
```

The first time, the script stops and shows the few commands that need `sudo`. After
that it creates the secrets, builds the images on the server and starts everything.
Run it again after each change and each time the certificate is renewed.

```bash
systemctl --user list-units 'azlo-*'             # What is running
journalctl --user -u azlo-api@1 -f               # Follow a log
systemctl --user restart azlo-grafana            # Restart one service
podman volume export azlo_postgres_data          # Stop azlo-db first for a safe copy
```

All of it runs on one server. For several customers, use a server or virtual machine each.

### CI/CD Pipeline

`.github/workflows/ci-cd.yml.EXAMPLE` builds the three images with Podman and pushes them
to the GitHub Container Registry. Rename it to `ci-cd.yml` to use it.

### Security Checklist

Before going to production:

- [ ] Change all default passwords in `.env`
- [ ] Generate strong `APP_SECRET` (min 32 characters)
- [ ] Use proper SSL certificates (Let's Encrypt)
- [ ] Configure firewall rules
- [ ] Set up email for alerts, and a time limit for the server's own log
- [ ] Set up automated backups
- [ ] Review and update CORS origins
- [ ] Enable rate limiting appropriate for your traffic

---

## 📊 Monitoring & Observability

### Grafana Dashboards

Access pre-built dashboards at `http://localhost:3000`:

- **Overview** - Is the app healthy right now? Opens first
- **API** - Speed and errors per route, database connections, memory, traces
- **Live Requests** - Everything reaching nginx, updated every 5 seconds
- **Server and Containers** - CPU, memory, disk and network (production only)

In production Grafana is not public. Open it through SSH with
`./scripts/grafana-tunnel.sh <ssh-host>`.

### Private Data in Logs

These defaults make it easier to look after personal data. They do not replace your own
privacy policy, or the agreements you need with customers and suppliers.

| What | Default | Change it in |
|---|---|---|
| Searches, passwords, emails and usernames | Never in logs or traces. `TestLogsAndTracesHoldNothingPrivate` fails if that changes | - |
| Logs, with visitors' addresses | Deleted after 30 days | `loki/loki-config.yml` |
| The server's own log | No time limit until you run the command that the deploy script shows | `/etc/systemd/journald.conf.d/azlo.conf` |
| Traces, with visitors' addresses | Deleted after an hour | `tempo/tempo-config.yml` |
| Activity log | Deleted after a year | `ActivityDays` in `api-service/internal/database/database.go` |
| Who can read logs, traces and metrics | Only Grafana. nginx and the database cannot reach them | `quadlet/azlo-monitor.network` |

If nginx cannot reach the API, its own error log holds the full address, also what was searched
for. That part is removed before it reaches Grafana, but stays in the server's own log.

**The activity log** (Settings → Activity, superadmins only) shows logins and who changed users,
locations and settings. The app can only add to it. To log your own actions, call `record()` in
`api-service/internal/repository/activity_repo.go` in the same transaction as the change, and add
a sentence to `www/assets/activity.js`.

### Alerts

Grafana → Alerting shows: API down (no container answers), an API container that hangs, many
server errors, many failed logins, disk almost full, certificate expires soon, and logs that have
stopped. Change the limits in `grafana/provisioning/alerting/rules.yml`.

To also get them by email, set these before the first `./scripts/deploy-prod.sh`:

```bash
export ALERT_EMAIL=you@example.com GRAFANA_SMTP_USER=you@example.com GRAFANA_SMTP_PASSWORD=app-password
```

The mail server is `GF_SMTP_HOST` in `quadlet/azlo-grafana.container`. To change a value later,
replace its secret and deploy again:

```bash
printf %s you@example.com | podman secret create --replace azlo_alert_email -
```

### Prometheus Metrics

Custom metrics exposed at `/metrics`:

- `http_request_duration_seconds` - Time and number of requests, by route and status code
- `db_pool_connections` and `db_pool_max_connections` - Database connections

### Distributed Tracing

OpenTelemetry traces are automatically collected:

- API request traces
- Database query spans
- Redis operation spans
- Cross-service correlation

---

## 🧪 Testing

Run all tests against a temporary database:

```bash
make test
```

They cover, among other things:

- ✅ Login, logout, registration, passwords and invites
- ✅ That each role reaches only what it should, also through the API directly
- ✅ Rate limiting and guessing of passwords
- ✅ That logs and traces hold nothing private, and the activity log cannot be changed
- ✅ Days with 23 and 25 hours, when the clocks change

---

## 🤝 Need Custom Development?

This template is a great starting point, but every business has unique needs. If you need help scaling this, automating complex workflows, or building a custom MVP, I can help.

### Services at [Azlo.pro](https://www.azlo.pro/en/)

- 🤖 **Custom Automation** - Streamline operations and reduce manual data entry
- ⚡ **Backend Development** - High-performance APIs in Go & Rust
- 🚀 **Rapid MVPs** - Move from idea to product validation fast
- ☁️ **Cloud Architecture** - Scalable, resilient infrastructure design

<div align="center">

**[Contact Me](https://www.azlo.pro/en/#contact)** • **[View Portfolio](https://www.azlo.pro/en/#blueprints)**

</div>

---

## 📚 Additional Resources

- [Go Documentation](https://go.dev/doc/)
- [PostgreSQL Best Practices](https://www.postgresql.org/docs/)
- [Podman and systemd (Quadlet)](https://docs.podman.io/en/latest/markdown/podman-systemd.unit.5.html)
- [Prometheus Query Examples](https://prometheus.io/docs/prometheus/latest/querying/examples/)
- [OpenTelemetry Go SDK](https://opentelemetry.io/docs/instrumentation/go/)

---

## 📄 License

This project is open-source and available under the **MIT License**.

See the [LICENSE](LICENSE) file for more details.

---

<div align="center">

### ⭐ Star this repo if you find it helpful!

**Built with ❤️ by [Azlo.pro](https://www.azlo.pro/en/)**

*Helping businesses ship faster with production-ready code*

</div>