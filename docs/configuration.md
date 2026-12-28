# JCore CLI Configuration

JCore CLI uses TOML files for configuration. Settings are merged from several files, and each setting belongs in some of them only.

## Configuration Files

From lowest to highest priority:

| File | Scope | Purpose |
| :--- | :---- | :------ |
| (built in) | | Each setting's default, listed below. |
| (the template's defaults) | project | Built into jcore, for the template `jcore.toml` names. A project scaffolded by an older jcore uses its own `defaults.toml` instead, until `jcore tidy` removes it. |
| `~/.config/jcore/config.toml` | global | Your own preferences and defaults for every project. |
| `jcore.toml` (project root) | project | The project's settings, committed and shared with the team. |
| `.localConfig.toml` (project root) | local | Your own overrides for one project, not committed. |

Your global config outranks the template's defaults, so a global value for a shared setting (say `wpDebugLog`) applies to every project that doesn't set it in `jcore.toml`.

`jcore config list all` shows every file, and `jcore config list` shows the merged result with where each value comes from.

## Where Settings Belong

Every setting has a scope class:

- **project**: describes one project (domains, remote server, plugins…). Set in `jcore.toml` (or the template's defaults) or `.localConfig.toml`, never in the global config, where it would leak into every project.
- **personal**: your own preference (log level, foreground or background mode…). Set in the global config or `.localConfig.toml`, never in the committed `jcore.toml`, where it would be imposed on the whole team.
- **shared**: allowed anywhere. A global value is your default for every project, which a project can override.

A setting in a file it doesn't belong in is ignored, with a warning that says how to remove it. `jcore update project` removes personal settings from `jcore.toml`.

`jcore config set` refuses to write a setting where it doesn't belong. Without `--global`, `--project` or `--local`, it writes personal settings to the global config, project settings to `jcore.toml`, and shared settings to `jcore.toml` inside a project or the global config outside one. `jcore config unset` works on any file, so it can clean up a misplaced value.

## Settings Reference

| Key                | Scope    | Type    | Default                                   | Description                                                                                           |
| :----------------- | :------- | :------ | :---------------------------------------- | :---------------------------------------------------------------------------------------------------- |
| `branch`           | project  | string  | `""`                                      | The git branch of the theme and plugins to track.                                                     |
| `dbCharset`        | project  | string  | `"utf8mb4"`                               | Character set of a freshly created local `wp-config.php`.                                             |
| `dbExclude`        | project  | array   | `[]`                                      | Tables to exclude from database imports/exports. Names may be given with or without the table prefix. |
| `dbPrefix`         | project  | string  | `"wp_"`                                   | WordPress database table prefix.                                                                      |
| `dbPullLegacy`     | project  | boolean | `false`                                   | Deprecated: use the legacy in-container script (`importdb`) for pulling database.                     |
| `debug`            | personal | boolean | `false`                                   | Enable CLI debug logging.                                                                             |
| `domains`          | project  | array   | `[]`                                      | List of domains for the project.                                                                      |
| `install`          | shared   | boolean | `true`                                    | Install dependencies (`make install`, or npm/pnpm and composer) and refresh Docker images on start.  |
| `knockdPorts`      | shared   | string  | `""`                                      | Port knocking sequence before SSH connections (e.g. `7000,8000:udp,9000`).                            |
| `knockdTimeout`    | shared   | number  | `60`                                      | Timeout in seconds to assume knocked port remains open.                                               |
| `localDomain`      | project  | string  | `""`                                      | The domain used for local development.                                                                |
| `localMail`        | shared   | boolean | `true`                                    | Keep local sites from sending real mail: mail goes to Mailpit, and plugins that send through a mail service (Mailgun, SMTP2GO, WP Mail SMTP and so on) don't load. |
| `logLevel`         | personal | number  | `2`                                       | Logging verbosity (0: error, 1: warn, 2: info, 3: verbose, 4: debug).                                 |
| `mediaPullLegacy`  | project  | boolean | `false`                                   | Deprecated: use the legacy in-container script (`importmedia`) for pulling media.                     |
| `mode`             | personal | string  | `"foreground"`                            | Docker run mode (`foreground` or `background`).                                                       |
| `mounts`           | project  | array   | `[]`                                      | Extra bind mounts for the `wordpress` and `web` containers, e.g. `"./app:/var/www/html/app"`. The source is relative to the project root. |
| `multiSite`        | project  | boolean | `false`                                   | The site is a subdomain multisite network: adds the multisite constants to `wp-config.php`.          |
| `objectCache`      | shared   | boolean | `true`                                    | Use the Redis object cache drop-in from the SpinupWP plugin, as on production, when the project has that plugin. |
| `phpVersion`       | project  | string  | (from `composer.json`, else the template) | PHP version `composer.json` targets (`config.platform.php`). `"8.4"` tracks the latest patch on `jcore update project`; `"8.4.12"` pins it. `jcore config set php` sets it too. |
| `pluginExclude`    | project  | array   | `[]`                                      | Plugins to exclude from syncing.                                                                      |
| `pluginGit`        | project  | array   | `[]`                                      | Plugins to be managed via Git submodules.                                                             |
| `pluginInstall`    | project  | string  | `"remote"`                                | Plugin installation mode (`remote` or `local`).                                                       |
| `pluginLocal`      | shared   | array   | `[]`                                      | Plugins only used locally (e.g. development tools), installed and activated after pulling plugins or the database. |
| `pluginLocalDisable` | shared   | array   | `[]`                                      | Plugins, by folder name, that never load locally, on top of the ones `localMail` turns off.           |
| `pluginPullLegacy` | project  | boolean | `false`                                   | Deprecated: use the legacy in-container script (`importplugins`) for pulling plugins.                 |
| `projectDefault`   | personal | string  | `"git@github.com:JCO-Digital/{name}.git"` | Default Git URL pattern for cloning.                                                                  |
| `projectName`      | project  | string  | `""`                                      | Name of the project.                                                                                  |
| `remoteDomain`     | project  | string  | `""`                                      | The domain of the remote/production site.                                                             |
| `remoteHost`       | project  | string  | `""`                                      | SSH host for the remote environment.                                                                  |
| `remotePath`       | project  | string  | `""`                                      | File path on the remote host.                                                                         |
| `replace`          | project  | array   | `[]`                                      | String replacements to perform during database import.                                                |
| `template`         | shared   | string  | `"jcore3"`                                | The project template. Globally, the default for new projects.                                         |
| `theme`            | project  | string  | (the template's)                          | The WordPress theme to activate.                                                                      |
| `themePullLegacy`  | project  | boolean | `false`                                   | Deprecated: use the legacy in-container script (`importthemes`) for pulling themes.                   |
| `verbose`          | personal | boolean | `false`                                   | Print more output.                                                                                    |
| `wpAdminEmail`     | shared   | string  | `"developer@jco.fi"`                      | Admin email of a freshly installed local site.                                                        |
| `wpAdminPassword`  | shared   | string  | `"wordpress"`                             | Admin password of a freshly installed local site.                                                     |
| `wpAdminUser`      | shared   | string  | `"admin"`                                 | Admin user created when a fresh local site is installed.                                              |
| `wpDbName`         | project  | string  | `"wordpress"`                             | Name of the local database.                                                                           |
| `wpDbPassword`     | project  | string  | `"wordpress"`                             | Password of the local database.                                                                       |
| `wpDbUser`         | project  | string  | `"wordpress"`                             | User of the local database.                                                                           |
| `wpDebug`          | shared   | boolean | `true`                                    | Enable `WP_DEBUG` in WordPress.                                                                       |
| `wpDebugDisplay`   | shared   | boolean | `true`                                    | Enable `WP_DEBUG_DISPLAY` in WordPress.                                                               |
| `wpDebugLog`       | shared   | boolean | `false`                                   | Enable `WP_DEBUG_LOG` in WordPress.                                                                   |
| `wpImage`          | shared   | string  | `"jcodigi/wordpress:latest"`              | Docker image to use for WordPress.                                                                    |
| `wpVersion`        | shared   | string  | `"latest"`                                | WordPress version to install.                                                                         |
| `xdebugPort`       | personal | number  | `9003`                                    | Port Xdebug connects back to the IDE on. Give projects you debug at the same time different ports.     |

### Extra `.env` variables

jcore writes `.env` from the settings on every start. Add variables of the
project's own, for its scripts say, to the `[env]` table of `jcore.toml` (or
`.localConfig.toml`, which wins). camelCase keys become SCREAMING_SNAKE_CASE:

```toml
[env]
stagingDomain = "example.dev.bojaco.com" # STAGING_DOMAIN
```

They override every other `.env` value except the ones jcore computes
itself (`REPLACE`, `COMPOSE_FILE`, `PHP_IDE_CONFIG`). A project scaffolded by
an older jcore may still have an `env-values.toml`, which jcore reads below
the settings until `jcore tidy` moves its values here.

### Xdebug with several projects

Every project's wordpress container gets `PHP_IDE_CONFIG=serverName=<localDomain>`,
so PhpStorm can map paths per project on a single listener. For IDEs that
listen on one port per project (e.g. VS Code), give each project you debug
at the same time its own `xdebugPort` (in `.localConfig.toml`, since it's a
personal setting).

## Branch-Specific Settings

You can define settings that only apply to a specific Git branch by using a TOML table with the prefix `branch-`.

Example:

```toml
projectName = "my-project"

[branch-develop]
wpImage = "jcodigi/wordpress:php8.1"
```

When on the `develop` branch, `wpImage` will be overridden. Branch tables work in a project's own files (`jcore.toml`, `.localConfig.toml`, and a legacy `defaults.toml`); in the global config they're ignored.
