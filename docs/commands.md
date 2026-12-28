# JCore CLI Commands

This document describes the available commands in JCore CLI.

## Global flags

Every command accepts:

- `--verbose`/`-v`: print more output (e.g. which config files were loaded).
- `--debug`/`-d`: print everything.
- `--quiet`/`-q`: print only errors.
- `--loglevel <n>`: set the numeric log level directly (0=error, 1=warn,
  2=info (default), 3=http, 4=verbose, 5=debug, 6=silly), overriding
  `-v`/`-d`/`-q`.
- `--letmebreakthings`: run anyway in a project that needs a newer jcore
  (see below), or while `pluginInstall` is the deprecated `composer` value.

With none of these passed, the effective level comes from the persisted
`logLevel` setting (default `2`/info). A flag always wins over that
setting for the current invocation only.

### Required jcore version

A project records the jcore versions it works with in `.jcore-version`, a
small file jcore writes and you commit:

```toml
minVersion = "4.13.0-beta.1"  # the oldest jcore that can run the project
updatedBy = "4.12.0"   # the jcore that last updated the project files
```

jcore refuses to run in a project whose `minVersion` is newer than itself,
and says how to update. Updating jcore itself (`update self`), `help`,
`version` and shell completion always work, and `--letmebreakthings` runs
anyway. A local build (its version comes from `git describe`) only gets a
warning, since it may already be newer than its last tag. Versions before
4.12 don't know the file, so they don't check it.

`minVersion` is the oldest version that can handle the files jcore writes,
built into jcore and raised when a change breaks older versions. It's set by
`init`, `create` and `update project`, and by `tidy` (which deletes files
older versions use), and only ever raised. `updatedBy` is set by `init`,
`create` and a full `update project`. The file is only rewritten when one of
them changes, and `start` never writes it.

### wp-cli warnings

Warnings, notices and deprecations from wp-cli (locally or over SSH) are
shown once, cut to a single line, and repeats are counted in a summary at
the end of the command. Errors are always shown in full. `--verbose` shows
warnings untruncated (still de-duplicated); `--debug` shows everything
unfiltered; `--quiet` hides warnings. The complete output of every jcore
command that ran wp-cli is written to `.jcore/logs/`, keeping the last 10.

## `init [name]`

Creates a new JCore project in a new directory (a sibling of the current
one), named after the project (slugified — `projectName` itself keeps the
name as given). Prompts interactively for anything not already given via
the `[name]` argument or `--template`/`--branch`:

- Project name, if `[name]` wasn't given.
- `--template`/`-t`: which embedded template to scaffold, from the
  template catalog (`jcore3`, `jcore2`, `jcore1`, `blank`). If given
  explicitly, an unknown template is an error, not a fallback.
- `--branch`/`-b`: git branch of the theme/plugins to track. If not given
  and the chosen template offers more than one branch, prompts to pick
  one; otherwise defaults to the template's own default branch (e.g.
  `hurricane` for `jcore3`).
- Unless `--notheme`/`-n` is passed, it also downloads and creates a child
  theme at `wp-content/themes/<slugified-project-name>` from the template's
  theme repository (for `jcore3`, `jcore-ilme` at the chosen branch),
  rewriting the theme's own `style.css` "Theme Name:" header and the
  project's `Makefile`/`pnpm-workspace.yaml` theme path references to
  match. Requires network access.
- Unless `--noplugins` is passed, it also installs the template's own list
  of plugins (`plugins` in the template catalog) directly from a GitHub
  release asset — for `jcore3`, `jcore-dynamic-archive` and `jcore-turva`,
  always their current latest release (each entry is that repo's
  `/releases/latest/download/<name>.zip` URL, which needs no version to
  keep in sync) — into `wp-content/plugins/<name>`, and adds each to
  `pluginGit` in `jcore.toml` (merged with, not replacing, whatever the
  template's own defaults already list there, e.g. `lohko`) so
  `jcore pull plugins`' remote sync doesn't delete them. If the template's
  catalog entry also sets `lohko = true` (e.g. `jcore3`), this same step
  downloads and installs the Lohko plugin into
  `wp-content/plugins/lohko` (see `jcore create block` below).
- Initializes a git repository, writes `jcore.toml` with `projectName`
  (and `branch`/`theme`, if set), and commits the initial scaffold (`git
add -A && git commit`). Also seeds `localDomain` (defaulting to
  `<slugified-project-name>.localhost`) and `domains` (defaulting to just
  that `localDomain`) if neither is already set — these back the local TLS
  cert and the `wordpress`/`web` containers' hostname(s). Left alone on a
  re-run of `init` in an existing project, so a customized value survives.
- Then generates `.env`, finalizes the project (`site.conf`/`php.ini`
  rendering), and installs dependencies (always, regardless of the
  `install` setting — see `start`) — all after the initial commit, since
  that per-environment output isn't part of the project's own history.

## `start`

Starts the WordPress environment for the current project.

- First runs the same folder/Docker pre-flight checks as `jcore doctor`
  (creating any missing `.jcore`/global folders, checking they're
  writable, and confirming the Docker daemon is reachable) — if either
  fails, it aborts with a clear error instead of letting a raw
  docker/compose error surface later.
- Several projects can run at the same time, behind the shared proxy (see
  `proxy`). `start` refuses only if this project would collide with
  another one:
  - another checkout with the same directory name exists elsewhere (both
    would share the same containers and database volume), or
  - a running project already serves one of this project's domains
    (`localDomain` / `domains`).
- Generates `.jcore/compose.proxy.yml`, a compose override that drops the
  project's host ports and puts it behind the proxy, and points compose at
  it with `COMPOSE_FILE` in `.env` (so plain `docker compose` commands in
  the project directory include it too). It also adds a small `loopback`
  service that routes WordPress's requests to its own site (wp-cron, REST,
  multisite subsites) to nginx.
- Starts the proxy if it isn't running. If an older jcore's project still
  holds ports 80/443, it offers to stop that project first.
- Writes the container entrypoints, scripts and nginx config to
  `.jcore/config`, from copies built into jcore, so every project runs the
  current ones. Projects customise them with hooks: `.config/entrypoint.d/*.sh`
  run in the `wordpress` container once WordPress is installed (e.g. for
  extra `wp config set` constants), and `.config/nginx/server.d/*.conf` are
  included in the nginx `server` block. A project's own copy in `.config`
  (from before jcore generated them) is used instead when it has local
  changes, with a warning; one without changes is reported as no longer
  used. jcore never deletes them, since teammates on an older jcore still
  use them.
- The built-in entrypoint defines `AUTOMATIC_UPDATER_DISABLED` in
  `wp-config.php`, since wp-cron now really runs locally and a production
  database brings its plugin auto-update settings along. When the project's
  own, older entrypoint runs instead, jcore defines it before start, in a
  throwaway `wordpress` container (WordPress core and `wp-config.php` live
  in the project's `wordpress` Docker volume). Change `wp-config.php` with
  `jcore run wp config set …`, or an `entrypoint.d` hook.
- If the project still has `.jcore/wordpress`, where WordPress core lived
  before it moved into the volume, prints how to delete it.
- Runs `docker compose up`, and prints the site, Adminer
  (`http://adminer.<localDomain>`) and mail (`http://mail.<localDomain>`)
  URLs.
- `--force`/`-f` is deprecated and does nothing.
- If `mode` is `foreground` (default), it stays in the foreground.
- Before starting, it also installs host-side dependencies: a Makefile's
  `install` target if one exists, otherwise npm/pnpm (from `package.json`)
  and Composer (from `composer.json`) packages, then `docker compose pull`
  to refresh images — unless the `install` setting is `false`. Use
  `--install`/`-i` to force this even when `install` is disabled.
- Writes the generated compose file, `compose.jcore.yml`, with the `mounts`
  setting added to the `wordpress` and `web` services, and points
  `COMPOSE_FILE` in `.env` at it, `compose.override.yml` (if the project has
  one) and the proxy override. A project's own `docker-compose.yml` is
  ignored when it matches its stored checksum; with local changes it's used
  instead of the generated file, with a warning, until the project has the
  `mounts` setting or a `compose.override.yml`. It's never deleted
  automatically (see `tidy`).
- Writes `wp-content/mu-plugins/jcore-local.php`, a must-use plugin that
  sends the site's mail to Mailpit and keeps mail service plugins from
  loading (the `localMail` setting), along with the plugins in
  `pluginLocalDisable`. `jcore pull` writes it too, before pulling. It does
  nothing outside a local environment, and a file of that name that jcore
  didn't generate is left alone.
- Makes sure git ignores the files jcore generates (`compose.jcore.yml`,
  `.jcore/`, `.env` and `jcore-local.php`), adding any missing ones to
  `.gitignore`. If one is
  already committed, it says how to untrack it.
- Also parses the compose files itself and creates every path Docker would
  otherwise create as root the moment a container starts, leaving it
  unwritable by build scripts running as a normal user:
  - bind-mount sources that don't exist yet (e.g. `./wp-content`,
    `./vendor`, `~/.config/jcore/ssh`, or any custom one a service adds);
  - mount points inside bind-mounted folders, e.g.
    `./wp-content/themes/site/build` for a `mounts` entry targeting
    `/var/www/html/wp-content/themes/site/build`.

  Anything already present (a folder or a file) is left as it is. It then
  checks those folders are writable (read-only mounts excepted), and aborts
  the start with a `sudo chown` command to fix them if they aren't, e.g.
  folders an older jcore let Docker create as root.
- Activates the configured `theme` (`wp theme activate`) once WordPress is
  actually reachable, running concurrently with the containers coming up
  (retrying for up to 2 minutes, since `docker compose up` blocks in the
  foreground until stopped) — a no-op if that theme is already active, so
  it never fights a theme you deliberately switched via wp-admin. If
  WordPress never becomes reachable in time, it warns and leaves you to
  activate it yourself with `jcore run wp theme activate <slug>`.

## `stop`

Stops the current project. With `--all`/`-a`, stops every running JCore
project. Run outside a project without `--all`, it asks which running
project to stop. The shared proxy keeps running (see `proxy stop`).

## `restart`

Restarts the current project. It runs every step `start` takes before
bringing containers up (pre-flight checks, `.env` and config generation,
clash checks, the proxy, dependencies), so configuration changes are picked
up, and only then stops the project's containers and runs
`docker compose up` again. If any of those steps fail, the project is left
running as it was. Other running projects are left alone.

Accepts the same `--detached` and `--install`/`-i` flags as `start`, and
like `start` stays in the foreground unless `mode` is `background`. A
foreground `start` in another terminal ends when its containers stop.

## `proxy [start|stop|status|logs]`

Manages the shared proxy (Traefik) that lets several projects run at once.
It owns host ports 80/443 and routes each request to the right project by
domain: `https://<domain>` and `https://*.<domain>` are passed through
(TLS included) to the project's own nginx, and
`http://adminer.<localDomain>` / `http://mail.<localDomain>` to its Adminer
and mail catcher. Plain `http://` site requests are redirected to https.
Its dashboard is at `http://traefik.localhost`.

`start` starts it automatically; it then keeps running, also across
reboots, until `jcore proxy stop`. Its compose file is written to
`~/.config/jcore/proxy/`, and it joins projects over the shared
`jcore-proxy` Docker network.

- `jcore proxy start`: Starts the proxy (offering to stop an older jcore's
  project holding ports 80/443).
- `jcore proxy stop`: Stops it. Projects keep running but are unreachable
  until it's started again.
- `jcore proxy status`: Shows whether it's running.
- `jcore proxy logs`: Follows its logs.

## `attach`

Attaches to the logs of the running containers.

- Runs `docker compose logs -f`.

## `shell`

Opens a bash shell inside the `wordpress` container.

- Writes `.jcore/shell.rc` (rewritten when its contents change) and starts
  bash with `--rcfile` pointing at it inside the container. That rcfile
  sources the container user's normal bashrc and registers wp-cli tab
  completion, so `wp <Tab>` completes commands, plugins and themes against
  the running site. If the rcfile can't be written, falls back to plain
  `/bin/bash`.

## `ssh [-- command...]`

Opens an ssh session on the project's remote server (`remoteHost`).

- Sends the port knock sequence first when `knockdPorts` is configured
  (skipped if the host was knocked within `knockdTimeout` seconds).
- Without arguments, opens a login shell, starting in `remotePath` when set.
- Anything after `--` is run on the remote instead (from `remotePath` when
  set), e.g. `jcore ssh -- wp plugin list`.
- Exits with ssh's (or the remote command's) exit code.

## `run [--xdebug] [--notices] <command> [args...]`

Runs a command inside the `wordpress` container, as its normal user in the
WordPress root, so wp-cli needs neither `--allow-root` nor `--path`. It works
from anywhere in the project and is meant for scripts and agents as much as
for typing:

```sh
jcore run wp option get siteurl
jcore run wp plugin list --format=json
jcore run wp db export - > dump.sql
```

- Everything after the command is passed to it unchanged, flags included.
  jcore's own flags go before it.
- A single quoted argument containing spaces is run through `sh -c`, so
  pipes and `&&` work inside the container: `jcore run "wp plugin list | wc -l"`.
- Xdebug is off for the command (`XDEBUG_MODE=off`), even when the project's
  `debug` setting turns it on for the site. `--xdebug` keeps the project's
  setting, e.g. to step-debug a wp-cli command. `XDEBUG_MODE` set in your
  shell is passed on instead.
- PHP deprecations and notices are hidden, and the remaining PHP warnings and
  errors go to stderr only, so stdout holds just the command's output.
  `--notices` shows them again. This uses PHP settings loaded only by the
  command run (`.jcore/php-cli/`, through `PHP_INI_SCAN_DIR`); the site keeps
  its own error reporting.
- A terminal is allocated only when stdin, stdout and stderr all are one.
  Otherwise stdout and stderr stay separate, and stdin is passed through.
- With shell completions installed (`jcore update self` or
  `make install-completions`), `jcore run wp <Tab>` completes through
  wp-cli in the `wordpress` container — the same suggestions as inside
  `jcore shell`. Completion is skipped (soft-fail) when the project or
  container isn't available.
- Exits with the command's exit code.

## `pull [plugins|db|media|themes|all]`

Pulls data from the remote environment to the local environment.

- Defaults to `plugins` and `db` if no target is specified.
- Database, plugin, media, and theme pulls run natively on the host: fetches the database via host SSH and pipes it directly into MariaDB in the `db` container, and syncs plugins, uploads, and themes via host `rsync`.
- When pulling media or themes, interactively prompts with a checklist to select which folders to sync.
- Can take a `--legacy` flag to fall back to the legacy in-container import scripts (`.config/scripts/import*`). Deprecated, to be removed in jcore 5: new projects don't include these scripts, and pulling with `--legacy` fails without them.
- Can take a `--dbfile <filename>` flag to import a specific SQL file.

## `sync <id|slug>`
Pushes **one** local post to the remote (`remoteHost`/`remotePath`, including
any `[branch-<name>]` override for the current git branch).
- Syncs content, title, excerpt, featured image and page template. The post's
  status is never changed on update.
- The remote post is matched by post type + slug. If none exists, it's created
  as a **draft**. If several match, you're asked which one to update.
- Referenced media is uploaded (`rsync --ignore-existing`, so existing remote
  files are never overwritten) and registered in the remote media library
  (`wp media import --skip-copy`, so URLs stay the same). Attachment IDs in
  blocks and `wp-image-N` classes are remapped, and `localDomain` URLs are
  rewritten to `remoteDomain`. If the remote has a *different* file at the same
  path, the command aborts.
- Always shows a summary and asks for confirmation. If the remote post was
  modified after the local one, or after the last `jcore pull db`, you have to
  type the slug to overwrite it.
- Before an update, the remote post and its meta are saved to
  `.jcore/sync-backups/`. Afterwards the content is read back and compared with
  what was sent.
- Like `jcore pull`, connects to the remote with the host's `ssh` and `rsync`
  (your SSH config and agent) and runs wp-cli there; the local site is read
  through wp-cli in the `wordpress` container. Multisite isn't supported.
- Flags:
  - `--type <post_type>`: narrow a slug lookup.
  - `--lang <slug>`: narrow a slug that several Polylang languages share
    (e.g. `--lang en`).
  - `--remote-id <id>`: update this remote post instead of matching one by
    slug. It must have the same post type (and Polylang language) and not be
    trashed. If its slug differs, it's kept.
  - `--dry-run`: show the plan without changing anything.
  - `--meta`: also copy custom post meta (ACF etc.). Prints a warning and asks
    for extra confirmation. IDs in ACF image, file, gallery, post-object,
    relationship and page-link fields are remapped. Other IDs stored in meta
    are **not**.
  - `--as <login>`: remote user to write as (default: the first administrator).
    Writing as a real user keeps WordPress from stripping markup.
  - `--menu <slug|name|id>`: sync a classic navigation menu instead of a post
    (see below).

#### Polylang
When Polylang (free or Pro) is active, it's used through its PHP API with
`wp eval`.
- The remote post is matched by type, slug **and language**. If the local post
  has a language, the command aborts when:
  - Polylang isn't active on the remote,
  - that language isn't set up there, or
  - a remote post with the slug has no language.
- A new post is given the local post's language, and its slug is saved again
  afterwards so Polylang Pro's shared slugs apply. If WordPress still changes
  the slug, you're told.
- The post is linked to the remote versions of its local translations, matched
  by slug and language. The remote's existing translation groups are merged,
  never unlinked. If a translation is already linked to other posts in a
  conflicting way, it's left alone with a warning. Translations that aren't on
  the remote yet are linked once you sync them.
- With Polylang media translation enabled, an existing attachment in the same
  language is preferred, and new attachments get the post's language.
- If the remote's Polylang settings copy data between translations (taxonomies,
  meta, featured image…), the summary warns that linked translations may
  change as well.

#### ACF
- Image, file and gallery values inside ACF block `data` are uploaded and
  remapped like other media. Post-object, relationship and page-link values
  are mapped to the remote post by slug, and by language under Polylang. A
  linked post that's missing on the remote aborts the sync, with the
  `jcore sync <id>` to run first.
- With `--meta`, the same remapping applies to ACF fields in post meta.
- Taxonomy and user fields are copied as-is (a warning lists them).

#### Gravity Forms
- `gravityforms/form` blocks and `[gravityform id="…"]` shortcodes are remapped
  to the remote form with the exact same title. If the form is missing on the
  remote, or several have that title, the sync aborts. Import missing forms
  with Forms → Import/Export first.

### `sync --menu <slug|name|id>`
Pushes **one** classic menu (`register_nav_menus` style) to the remote.
- The remote menu is matched by slug, falling back to name. If there is none,
  it's created.
- Items linking to pages or posts are mapped to the remote by post type + slug,
  and term links by taxonomy + slug. Custom link URLs are rewritten to
  `remoteDomain`. If any linked page or term is missing on the remote, the
  command aborts before changing anything and lists them (for pages, it prints
  the `jcore sync <id>` command to run first).
- Items that match an existing remote item are updated in place, and only the
  fields that differ are changed. New items are added, nested under the right
  parents.
- Remote items that aren't in the local menu are listed in red and removed only
  if you confirm a second prompt (default No).
- Theme locations the local menu uses are assigned on the remote only if
  they're free. A location that already shows another menu is left alone.
- Before an existing menu is changed, it's saved to `.jcore/sync-backups/`,
  along with every remote menu's locations. If a remote item was modified
  after your last `jcore pull db`, you have to type the menu slug to continue.
- With Polylang, linked pages and terms are matched in the same language. Theme
  locations are assigned per language through Polylang's own settings, only
  where the slot is free, and the backup includes Polylang's location map.
- Not synced: custom meta on menu items (e.g. mega-menu or ACF fields; you get
  a warning if there is any). Block-theme `wp_navigation` menus aren't
  supported.
- Works with `--dry-run` and `--as`. `--type`, `--lang` and `--meta` don't
  apply.

### `sync --pull <remote id|slug>` / `sync --pull --menu <slug|name|id>`
Pulls **one** remote post (or classic menu) to the local site: everything above,
in reverse. The remote is only read; every write goes to the local site.
- The local post (or menu) is matched the same way, backed up to
  `.jcore/sync-backups/` before it's changed, and drift (a local post modified
  after the remote one or after your last `jcore pull db`) needs the slug typed.
- Referenced media is downloaded (`rsync --ignore-existing`, so existing local
  files are never overwritten) and registered in the local media library.
  Attachment, ACF and Gravity Forms IDs are remapped to the local ones, and
  `remoteDomain` URLs are rewritten to `localDomain`. If you have a *different*
  file at the same path locally, the command aborts.
- With Polylang, the post gets the remote post's language and is linked to the
  local versions of its remote translations. Linked ACF posts, menu pages and
  terms that are missing locally abort the pull, with the
  `jcore sync --pull <id>` to run first.
- A post created locally keeps the remote post's status and date (a push
  creates a draft), plus its parent and author when they exist locally.
- All the flags work the same way, with the local site as the target:
  `--local-id <id>` picks the local post to update (instead of `--remote-id`),
  `--as` is the local user to write as, and `--meta` copies the remote post's
  meta.

## `clone <repository> [name]`

Clones an existing JCore project from a Git repository.

- If only a name is given, it uses the `projectDefault` setting to construct the Git URL.
- Initializes submodules, then switches the `wp-content/themes/jcore2` theme
  submodule (if present) to the cloned project's own `branch` setting.
- Reloads settings from the freshly cloned project's own config files, then
  generates `.env`, finalizes the project (`site.conf`/`php.ini`
  rendering), and installs dependencies (always, regardless of the
  `install` setting — see `start`).

## `update`

Shows the available update subcommands (`project` and `self`). It doesn't
update anything on its own.

## `update project`

Updates the current project files from the template.

- You can specify specific targets to update.
- Without targets, it also removes personal settings (e.g. `mode`,
  `logLevel`) from `jcore.toml`, where they're ignored. The file is only
  rewritten when there's something to remove.
- It records the jcore versions the project works with in
  `.jcore-version` (see [Required jcore version](#required-jcore-version)).

## `update self`

Updates the JCore CLI binary itself to the latest GitHub release.

- Downloads the release asset matching the current OS/arch, verifies it against
  its detached Ed25519 signature (`<asset>.minisig`), and replaces the running
  executable in place. Aborts without touching the binary if verification fails.
- `--force` / `-f`: reinstall even if already on the latest version, and skip
  the confirmation prompt.
- Every command run does a cheap, non-blocking check for a newer release (at
  most once every 24h): if one is due, a detached background process performs
  it and records the result, so it never adds latency to the command you
  actually ran. If a newer version was found, the _next_ invocation prints a
  one-line notice suggesting `jcore update self`.
- Set `JCORE_NO_UPDATE_CHECK=1` to disable this check entirely (e.g. in CI).
- On every successful run (whether it actually updated the binary or found
  you already current), it also (re)installs bash/zsh/fish completions by
  running `completion <shell>` on the resulting binary and writing the output
  to the same paths `make install-completions` uses. This is best-effort and
  never fails the update itself. Note that zsh only picks these up
  automatically if that directory is already on `$fpath` (e.g. via `make
install-completions`, which the project doesn't set up automatically) —
  bash (with the bash-completion framework) and fish work out of the box.

## `config`

Manages configuration settings. Settings live in one of three TOML files:
global (`~/.config/jcore/config.toml`), project (`<project>/jcore.toml`), or
local (`<project>/.localConfig.toml`, meant for gitignored per-checkout
overrides). Each setting is a project, personal or shared setting, which
decides the files it may be set in (see [configuration](configuration.md)):
project settings never go in the global config, personal ones (e.g. `debug`,
`mode`, `logLevel`) never in `jcore.toml`. A setting in the wrong file is
ignored with a warning.

The project files can also contain a `[branch-<name>]` table to override
settings only while that git branch is checked out, e.g.:

```toml
remoteHost = "prod.example.com"

[branch-staging]
remoteHost = "staging.example.com"
```

This applies everywhere settings are read — the actual running commands,
`jcore config list`, and `jcore config edit` — not just for display. The
`config set`/`unset` CLI is hand-edit-only for branch tables (it always
targets top-level settings); `jcore config edit` can write into one, per
the rule below.

- `jcore config list [active|global|project|local|defaults|all]`: Lists
  settings. `active` (default) shows the fully merged view, with each
  value annotated with which scope it actually resolves from (`global`,
  `project`, `local`, or `default` if nothing overrides it) — plus
  `@<branch>` appended if that came from a branch override table.
  `global`/`project`/`local` show only what's explicitly set in that one
  scope's file (branch-adjusted), with `@<branch>` annotated on any value
  that specifically comes from that file's own branch table rather than
  its top level, and a note on any value that's ignored because it
  doesn't belong in that file. `defaults` shows the template's defaults (built into
  jcore for the template `jcore.toml` names, or a legacy project's own
  `defaults.toml`) — a real resolution layer below Global scope
  that isn't itself writable via `config set`/the TUI, so this is the only
  way to see it directly; outside a project it just says so. `all` shows
  every one of the above (`defaults` only inside a project) one after
  another.
- `jcore config set <key> <value>`: Sets a configuration value, coerced to
  the setting's real type (bool/int/list), not stored as a raw string. A
  bool setting accepts `true`/`yes`/`on`/`y`/`t`/`1` (case-insensitive) as
  true and anything else as false — it never errors on an unrecognized
  value. Without `--global`, `--project` or `--local`, personal settings
  go to the global config, project settings to `jcore.toml`, and shared
  settings to `jcore.toml` inside a project or the global config outside
  one. A setting is refused in a file it doesn't belong in.
  - Special pseudo-setters:
    - `wpe <name>`: Sets up WP Engine remote settings.
    - `php <version>`: Sets the WordPress PHP image version.
- `jcore config unset <key>`: Removes a configuration setting from the
  targeted scope's file, wherever it is, so a misplaced value can be
  cleaned up.
- `jcore config edit`: Opens a full-screen interactive editor listing every
  known setting, its current effective value, and which scope (default,
  global, project, or local — with `@<branch>` appended if that value comes
  from a branch override) that value comes from. Run outside a project, it
  only lists personal and shared settings — project settings
  (`remoteDomain`, `wpDbName`, etc.) can't be set in the global config. Settings with a fixed set
  of known values (e.g. `mode`, `pluginInstall`) are edited via an up/down
  select list of those values instead of free text; if the current value
  isn't one of them (a hand-edited or legacy value), it's shown as an extra,
  pre-selected choice so leaving it alone and pressing enter is a no-op.
  Editing (or resetting, `x`) a setting always acts on wherever its value is
  actually coming from:
  if it's already overridden somewhere — even somewhere a fresh value
  wouldn't normally be allowed, e.g. a hand-set project-level override of a
  global-only setting — the edit updates that override in place, since
  writing anywhere else wouldn't change anything (a more specific override
  would still win). A value currently coming from a branch table is edited
  in that branch's table, not the file's top level. Only a setting with no
  existing override anywhere picks a scope by category: Global for
  CLI-behavior settings, Project for everything else (Global if not inside
  a project). `/` to filter, `q` to quit.
- `--global`, `--project`, and `--local` flags specify the scope for
  `set`/`unset`. With none given, it defaults to Project when run inside a
  project, or Global otherwise.

`pluginInstall = "composer"` is deprecated (it breaks the mainWP/wp-cli
workflow) and jcore refuses to run any command other than `config`/
`completion` while it's set — fix it with `jcore config set pluginInstall
remote` (or `local`, or via `config edit`), or pass the global
`--letmebreakthings` flag to proceed anyway.

## `skills-sync`

Pulls the shared J&Co agent skills from
[JCO-Digital/jcore-skills](https://github.com/JCO-Digital/jcore-skills) and
installs them into Claude Code. It works from any directory and doesn't need
a project.

- Clones the repo (shallow) into a checkout that jcore manages at
  `$XDG_DATA_HOME/jcore/jcore-skills` (default
  `~/.local/share/jcore/jcore-skills`). Later runs fetch the remote's default
  branch and hard-reset onto it, so any edits made in that checkout are lost.
  Do your skill work in your own clone of the repo.
- Symlinks every top-level directory that has a `SKILL.md` into Claude
  Code's global skills directory (`~/.claude/skills`, or
  `$CLAUDE_CONFIG_DIR/skills` if that's set). Symlinks that already point at
  the checkout are left as they are. Symlinks into the checkout for skills
  that were removed upstream get deleted.
- If a skill's name is already taken by a symlink that points somewhere else
  (for example your own development clone), that symlink is left alone.
  `--force`/`-f` replaces it. A real file or directory with that name is
  never touched, even with `--force`.
- `--repo <url>` pulls from a different git URL, such as a fork or an SSH
  remote.

## `checksum`

Manages file checksums to track changes in core files.

- `jcore checksum list`: Lists files and their checksum status (OK, Changed, Missing).
- `jcore checksum set <file1> <file2> ...`: Sets the current checksum for the specified files.

## `doctor`

Checks the system for potential issues.

- Verifies that necessary folders exist and have correct permissions.
- Checks if required external commands (like `docker`, `git`) are installed and available.
- Checks that Docker Compose is 2.24 or newer (needed by the proxy override).
- Reports whether the shared proxy is running, and what holds ports 80/443
  if it isn't.

## `migrate`

Migrates a legacy JCore project to the current format.

- Removes `docker-compose.yml` if it matches its stored checksum, since jcore
  generates the compose file itself. A modified one is only removed if you
  confirm; otherwise it stays in use until its changes are moved to
  `compose.override.yml`.

## `create`

- `jcore create block`: If Lohko isn't installed yet, offers to install it
  (downloaded fresh from GitHub into `wp-content/plugins/lohko`) and lets
  you pick which of its bundled example blocks to keep — any left
  unselected are deleted. Then prompts for a name, a Lohko block template
  (`dynamic` or `static`), and a description, and creates the block at
  `wp-content/plugins/lohko/src/<slug>`.
- `jcore create user`: Prompts to create a new WordPress user in the running environment.

## `status`

Shows whether the shared proxy is running, and each running JCore project
with its site, Adminer and mail URLs.

## `tidy [--yes]`

Deletes the project files jcore has replaced and no longer uses, so nothing
is lost:

- `docker-compose.yml`, replaced by the generated `compose.jcore.yml`;
- the entrypoints, scripts and nginx config in `.config`, now generated in
  `.jcore/config` on every start;
- the legacy pull scripts in `.config/scripts`, replaced by `jcore pull`
  (kept while a `*PullLegacy` setting uses them);
- the `.md5sum.*` checksum files of very old jcore versions;
- `defaults.toml` and `env-values.toml`, now built into jcore. First, tidy
  names the template in `jcore.toml` and moves every value that would
  otherwise change there: `defaults.toml` values that differ from the
  template's built-in defaults, and changed `env-values.toml` values, as
  settings or in the `[env]` table. It adds the lines to `jcore.toml` as
  it is, keeping its order and comments. A moved value outranks your global
  config, as everything in `jcore.toml` does.

The other files are only deleted when they have no local changes (they
match their stored checksum). It also removes the stored checksums of
files that are missing, even when it deletes nothing.

Files with local changes are never deleted: jcore keeps using them and warns
about them on start. Files jcore merely stopped scaffolding (a build script,
say) aren't touched either, since the project may still use them. While a
customised `docker-compose.yml` is in use, nothing in `.config` is deleted.

Older jcore versions still use these files, so only tidy a project once
everyone on it runs jcore 4.13.0-beta.1 or later. Tidying raises the project's
`minVersion` to match (see [Required jcore version](#required-jcore-version)). It lists the files and asks before
deleting them; `--yes`/`-y` skips the question, and without a terminal it
only lists them. The deletions are left for you to commit. Unlike `clean`,
it never touches containers, volumes or the database.

## `clean [all|docker]`

- `jcore clean`: Cleans containers and volumes for the current project.
- `jcore clean all`: Cleans all non-running JCore projects and prunes Docker.
- `jcore clean docker`: Prunes Docker containers, images, volumes, and networks.
