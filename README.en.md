# CPA Quota History

[简体中文](README.md) · English

See remaining quota, reset times, and usage trends for multiple Codex and Claude accounts in the CLIProxyAPI (CPA) Management Center. The plugin checks upstream subscription quotas in the background and stores history in a local SQLite database.

## What you can see

- **Quota by account.** The account picker uses the display name from CPA's Auth Files page and shows the credential index (`auth_index`). Select a Codex or Claude account to see its quota windows, remaining percentages, and reset times.
- **Usage over time.** Explore the last 24 hours, 7 days, 30 days, or 90 days. History starts when you enable the plugin, and a new point is saved when the quota state changes.
- **Collection status.** The plugin checks every five minutes by default. When a check fails, the dashboard keeps the most recent successful values and shows the error.

## Compatibility

| Requirement | v0.1.2 |
| --- | --- |
| CPA | Standalone CLIProxyAPI v8.1.11 |
| Packages | Linux, macOS, and Windows on amd64 and arm64. Linux requires glibc 2.34+ |
| Accounts | Codex or Claude OAuth accounts configured in CPA |

Claude support covers the percentage-based windows returned by the upstream service, including the standard five-hour and weekly limits and separate limits for models such as Opus and Sonnet. The percentage chart excludes extra usage billed in currency.

Choose the package that matches the operating system and architecture of the CPA process. For native CPA on Apple Silicon, use the macOS arm64 package. For Docker, use the Linux package that matches the container architecture.

## Install and enable

### Install from the CPA Plugin Store

Once the plugin is listed, search for **CPA Quota History** (CPA 额度历史, `cpa-quota-history`) in the Management Center's Plugin Store. Install it, make sure it is enabled, and configure the management key as described below.

### Install manually

1. Download the ZIP for your platform and `checksums.txt` from [GitHub Releases](../../releases). In the same directory, run `shasum -a 256 -c --ignore-missing checksums.txt` to verify the downloaded package.
2. Extract the ZIP and place `cpa-quota-history.so` (Linux), `cpa-quota-history.dylib` (macOS), or `cpa-quota-history.dll` (Windows) in CPA's configured plugin directory.
3. Merge these settings into the existing `plugins` section. Keep your current `dir` value if you already use a custom plugin directory.

   ```yaml
   plugins:
     enabled: true
     dir: plugins
     configs:
       cpa-quota-history:
         enabled: true
   ```

### Configure the management key and open the dashboard

1. Set `CPA_QUOTA_MANAGEMENT_KEY` to the existing CPA management key in the environment of the CPA process or container. If it is empty and `MANAGEMENT_PASSWORD` is already set, the plugin uses that value. Set the key through your service's environment or secret configuration. Local management access is sufficient.
2. Restart CPA. Open **CPA 额度历史** in the same instance's Management Center, or go directly to `/v0/resource/plugins/cpa-quota-history/dashboard`.
3. When opened from the same-origin Management Center, the dashboard connects automatically if you selected **Remember password** at sign-in. You can also enter the management key manually. A manually entered key stays in the current page's memory, and background collection continues after you close the page.

### Docker Compose

Put `compose.yaml`, `config.yaml`, and `.env` in a new deployment directory. This example maps container port 8317 to host port 8318, so it can run alongside an existing local CPA instance.

`compose.yaml`

```yaml
services:
  cpa:
    image: eceasy/cli-proxy-api:v8.1.11
    platform: linux/amd64
    ports:
      - "127.0.0.1:8318:8317"
    environment:
      MANAGEMENT_PASSWORD: ${CPA_MANAGEMENT_PASSWORD:?Set CPA_MANAGEMENT_PASSWORD first}
      CPA_QUOTA_LOCAL_URL: http://127.0.0.1:8317
      CPA_QUOTA_HISTORY_DB: /CLIProxyAPI/plugins/cpa-quota-history-data/history.sqlite3
    volumes:
      - ./config.yaml:/CLIProxyAPI/config.yaml
      - ./auths:/root/.cli-proxy-api
      - ./plugins:/CLIProxyAPI/plugins
    restart: unless-stopped
```

`config.yaml`

```yaml
config-version: 8
server:
  host: 0.0.0.0
  port: 8317
oauth:
  auth-dir: /root/.cli-proxy-api
plugins:
  enabled: true
  dir: /CLIProxyAPI/plugins
  configs:
    cpa-quota-history:
      enabled: true
```

Generate a management key, extract the verified ZIP into `plugins`, and start the container.

```bash
mkdir -p auths plugins
(umask 077; printf 'CPA_MANAGEMENT_PASSWORD=%s\n' "$(openssl rand -hex 24)" > .env)
unzip cpa-quota-history_0.1.2_linux_amd64.zip -d plugins
docker compose up -d
```

Use the management key in `.env` to sign in to the [Management Center](http://127.0.0.1:8318/management.html) and open **CPA 额度历史**. Background collection also uses `MANAGEMENT_PASSWORD` and connects to `127.0.0.1:8317` inside the container. The host stores OAuth credentials in `auths/` and the quota database at `plugins/cpa-quota-history-data/history.sqlite3`.

On an arm64 host, set `platform` to `linux/arm64` and extract `cpa-quota-history_0.1.2_linux_arm64.zip`.

If you need to add OAuth credentials, see the [official CPA Docker Compose guide](https://help.router-for.me/docker/docker-compose) for the callback port mappings. For an existing CPA container, enable the plugin in your current configuration, mount the plugin and the history database directory, and set `CPA_QUOTA_MANAGEMENT_KEY` to that instance's existing management key.

## Optional configuration

| Environment variable | Default | Purpose |
| --- | --- | --- |
| `CPA_QUOTA_LOCAL_URL` | `http://127.0.0.1:8317` | CPA's local HTTP URL. Only loopback IP addresses are accepted. If your reverse proxy terminates TLS, use CPA's internal HTTP URL. |
| `CPA_QUOTA_HISTORY_DB` | `plugins/cpa-quota-history-data/history.sqlite3` | Database path. Relative paths are resolved from CPA's working directory. For Docker deployments, mount the database directory on a persistent volume. |
| `CPA_QUOTA_INTERVAL_SECONDS` | `300` | Collection interval from 300 to 86,400 seconds. |

Click **Collect now** (立即采集) on the dashboard to check the latest quotas for all supported accounts. If a collection is already running, the dashboard waits for that run to finish. The next scheduled run is timed from the end of the current run.

## Data and permissions

- The plugin lists Codex and Claude OAuth credentials through the local CPA Management API. CPA uses the selected credential to query its upstream quota endpoint. Dashboard access to accounts and history requires CPA management authentication.
- Quota collection is read-only. SQLite stores account display names, quota snapshots, and history. Management keys and OAuth tokens are never stored in SQLite. A management key entered on the dashboard stays in page memory.
- An increase in remaining quota reflects what the plugin observed at that check. History starts when the plugin is enabled. The current version does not import the original Streamlit database. Recreating a credential with a different `auth_index` starts a separate history series.
- If management authentication fails during background collection, the plugin stops automatic retries. Check the management key used by the service and restart CPA.

## Build from source

Use Go 1.26.10 and a C compiler. In a Linux build environment, run the following commands.

```bash
CGO_ENABLED=1 go test -buildvcs=false ./...
CGO_ENABLED=1 go build -buildvcs=false -trimpath -buildmode=c-shared \
  -ldflags="-s -w" -o cpa-quota-history.so .
```

Use the Linux CLIProxyAPI v8.1.11 binary for integration testing. The smoke test uses an isolated configuration and test data.

```bash
./smoke.sh /path/to/cli-proxy-api ./cpa-quota-history.so
node verify-ui.mjs
```

## Releases

The [Release plugin workflow](.github/workflows/release.yml) builds the plugin for six target platforms and tests whether CLIProxyAPI v8.1.11 can load it. Linux builds also check glibc 2.34 compatibility. Run the workflow manually to verify the build and packaging. Push a `v<version>` tag to have GoReleaser publish the six packages and the Plugin Store's required `checksums.txt` in a single release.

## Credits

This plugin grew out of [codex-usage-ui](https://github.com/onewesong/codex-usage-ui). The native plugin ABI follows the [CLIProxyAPI v8.1.11 example](https://github.com/router-for-me/CLIProxyAPI/tree/v8.1.11/examples/plugin/management-api). See [NOTICE-CPA-ABI.txt](NOTICE-CPA-ABI.txt) for the corresponding license notice.
