# WordPress Container

A robust, containerized WordPress development environment by JCO Digital. This setup provides a complete stack for local WordPress development, including automated installation, SSL termination, database management, and mail trapping.

## Features

- **Automated Setup**: Automatic WordPress core download and installation.
- **SSL/TLS**: Built-in certificate generation for local HTTPS.
- **Database Management**: MariaDB with Adminer for easy database access.
- **Mail Trapping**: Mailpit to catch all outgoing emails during development.
- **Object Cache**: Redis with SpinupWP's object cache drop-in, as on production.
- **Tooling**: Includes WP-CLI, Composer, and SSH agent forwarding.
- **Custom Scripts**: Pre-configured scripts for importing databases, media, and plugins.

## Prerequisites

Ensure you have the following installed on your host machine:

- Docker and Docker Compose
- Node.js & npm / pnpm (for linting and local tools)
- Composer

## Getting Started

1. **Clone the repository**:
   ```bash
   git clone <repository-url>
   cd wordpress-container
   ```

2. **Configure Environment**:
   Set your local domain and any other settings in `jcore.toml` (see `jcore config`). jcore generates `.env` from them on every start.

3. **Start the containers**:
   ```bash
   jcore start
   ```
   On the first run, the `tlscerts` container will generate local certificates, and the `wordpress` container will download WordPress core and set up the database.

4. **Access the site**:
   Once the containers are running, navigate to the `LOCAL_DOMAIN` you configured (defaulting to the Nginx service aliases).

## Service Overview

Several projects can run at the same time: a shared JCore proxy (Traefik,
started automatically by `jcore start`) owns host ports `80`/`443` and routes
each request to the right project by its domain.

- **Web (Nginx)**: Serves `https://LOCAL_DOMAIN` (and `*.LOCAL_DOMAIN` for multisite) through the proxy, with its own TLS certificate.
- **WordPress (PHP-FPM)**: The main PHP container (running as user 1000).
- **Database (MariaDB)**: Persistent database storage.
- **Adminer**: Database management UI at `http://adminer.LOCAL_DOMAIN`.
- **Mailhog (Mailpit)**: Email testing tool. UI at `http://mail.LOCAL_DOMAIN`.
- **Redis**: Persistent object cache. Projects with the SpinupWP plugin get its `object-cache.php` drop-in, as on production (turn off with `objectCache = false`). Flushed after every database import; after editing the database directly, flush it with `jcore run "wp cache flush"`.
- **Loopback**: Forwards WordPress's requests to its own site (wp-cron, REST, multisite subsites) to Nginx.

## Configuration

### Environment Variables
jcore generates `.env` from the project's settings on every start, so don't edit it. Key variables include:

- `LOCAL_DOMAIN`: The local development URL (e.g., `project.test`).
- `WP_DB_NAME`, `WP_DB_USER`, `WP_DB_PASSWORD`: Database credentials (default: `wordpress`).
- `WP_IMAGE`: The Docker image for the WordPress service.
- `MULTISITE`: Set to `true` to enable WordPress Multisite (Subdomain install).
- `WP_DEBUG`: Boolean to toggle WordPress debug mode.

Add variables of your own (for your own scripts, say) to the `[env]` table of
`jcore.toml`:

```toml
[env]
stagingDomain = "example.dev.bojaco.com" # STAGING_DOMAIN in .env
```

### Compose Files
jcore generates the project's compose file, `compose.jcore.yml`, on every
start, so every project runs on the current setup. Don't edit or commit it
(it's in `.gitignore`).

Extra bind mounts go in the `mounts` setting in `jcore.toml`. Each one is
added to both the `wordpress` and `web` containers:

```toml
mounts = ["./app:/var/www/html/app"]
```

Anything else (extra services, ports) goes in `compose.override.yml`, which
jcore merges on top of the generated file. Commit that one.

Older projects carry their own `docker-compose.yml`. Without local changes
jcore ignores it and it can be deleted. With local changes jcore keeps using
it, but updating the project no longer updates it: move extra bind mounts
into `mounts`, anything else into `compose.override.yml`, then delete
`docker-compose.yml`.

### PHP Configuration
Custom PHP settings can be adjusted in `php.ini`. The default configuration is optimized for development:
- `memory_limit`: 256M
- `upload_max_filesize`: 50M
- `post_max_size`: 75M
- **Xdebug**: Pre-configured to connect to `host.docker.internal` in `develop` mode.

### File Structure
- `wp-content/`: This directory is mapped to the container and contains your themes, plugins, and uploads.
- `.config/`: Project-specific hooks for the containers (see below).
- `.jcore-version`: The jcore versions the project works with, written by jcore. jcore refuses to run the project if it's older than `minVersion`: run `jcore update self`.
- `.jcore/`: Internal storage for SSL certificates, SQL dumps and other generated files, including the container entrypoints and nginx config jcore writes to `.jcore/config` on every start.

### Customising the Containers
jcore generates the container entrypoints, scripts and nginx config on every
start, so every project runs the current ones. Don't edit them in
`.jcore/config`; use these hooks instead, and commit them:

- `.config/entrypoint.d/*.sh`: run in name order in the `wordpress`
  container once WordPress is installed, e.g. to add a constant:

  ```sh
  wp config set --path="$WEBROOT" --type=constant MY_CONSTANT value
  ```

- `.config/nginx/server.d/*.conf`: included in the nginx `server` block,
  e.g. for redirects.

Older projects carry their own copies of these files in `.config`. Without
local changes jcore ignores them, and they can be deleted once everyone on
the project runs jcore 4.11 or later: `jcore tidy` deletes them, along with
other files jcore has replaced. With local changes jcore keeps using them,
but they no longer get updates: move the project-specific parts into the
hooks, then delete them.

WordPress core and `wp-config.php` live in the project's `wordpress` Docker
volume, not in the project folder. Change `wp-config.php` with
`jcore run wp config set …`. For editor completion of WordPress functions,
use the `php-stubs/wordpress-stubs` dev dependency in `composer.json`.

## Pulling From Production

`jcore pull` fetches the database, plugins, themes and media from the remote
server (see `jcore pull --help`).

## Development Tools

### Linting and Formatting
The project uses WordPress coding standards and Prettier.
```bash
pnpm install
# Run prettier
pnpm exec prettier --write .
```

### WP-CLI
You can run WP-CLI commands directly through the wordpress container:
```bash
jcore run "wp plugin list"
```

## Templates

The `templates/` directory contains various JCORE theme configurations defined in `templates.toml`. These templates facilitate scaffolding new projects with specific theme versions or child theme structures:

- **jcore3**: Uses the "hurricane" branch of the `jcore-ilme` theme.
- **jcore2**: Sets up a child theme (branches like "grasshopper") and includes `jcore2` as a git submodule.
- **jcore1**: Sets up a child theme with the original `jcore` theme as a submodule.
- **blank**: A clean starting point for custom development.

### Scaffolding a Template
Template settings are applied during the initial container setup or can be manually triggered if the project configuration supports it. Submodules are automatically mapped to `wp-content/themes/`.

## License
This project is licensed under the GPL.
