<img width="1789" height="1001" alt="image" src="https://github.com/user-attachments/assets/667ee956-3a2f-4d8f-8c6d-741f08e216ca" />

# CPA 额度历史

简体中文 · [English](README.en.md)

在 CLIProxyAPI（CPA）管理中心查看多个 Codex 和 Claude 账号的剩余额度、重置时间和历史趋势。插件在后台采集上游订阅额度，并将历史保存在本地 SQLite。

## 可以看什么

- **按账号查看额度。** 账号下拉框沿用 CPA「认证文件」的显示名称，并附上凭证索引 `auth_index`。可查看 Codex 和 Claude 的额度窗口、剩余百分比和重置时间。
- **回看用量变化。** 看板提供 24 小时、7 天、30 天和 90 天视图。启用后开始积累数据，额度状态变化时写入历史。
- **了解采集状态。** 默认每 5 分钟检查一次。采集失败时保留最近一次成功的数据，并显示失败状态。

## 首发兼容性

| 项目 | v0.1.2 |
| --- | --- |
| CPA | 单机 CLIProxyAPI v8.1.11 |
| 安装包 | Linux、macOS、Windows 的 amd64 和 arm64。Linux 要求 glibc 2.34+ |
| 账号 | 已在 CPA 中配置的 Codex 或 Claude OAuth 账号 |

Claude 支持上游返回的百分比额度窗口，包括常规 5 小时、周额度以及 Opus、Sonnet 等独立额度。按金额计费的额外用量不进入百分比趋势图。

安装包按 CPA 进程的系统和架构选择。Apple Silicon 上原生运行 CPA 时使用 macOS arm64 包。通过 Docker 运行时使用与容器架构一致的 Linux 包。

## 安装与启用

### 从 CPA 插件商店安装

商店收录后，在 CPA 管理中心的插件商店搜索 **CPA 额度历史**（`cpa-quota-history`），安装并确认已启用插件。然后完成下方的管理密钥配置。

### 手动安装

1. 从 [GitHub Releases](../../releases) 下载对应平台的 ZIP 和 `checksums.txt`。在同一目录执行 `shasum -a 256 -c --ignore-missing checksums.txt` 校验已下载的安装包。
2. 解压后，把 `cpa-quota-history.so`（Linux）、`cpa-quota-history.dylib`（macOS）或 `cpa-quota-history.dll`（Windows）放进 CPA 配置的插件目录。
3. 将以下配置合并到现有的 `plugins` 配置下。若已自定义 `dir`，继续使用实际目录。

   ```yaml
   plugins:
     enabled: true
     dir: plugins
     configs:
       cpa-quota-history:
         enabled: true
   ```

### 配置管理密钥并打开看板

1. 在运行 CPA 的进程或容器中，将 `CPA_QUOTA_MANAGEMENT_KEY` 设为现有 CPA 管理密钥的原文。若该进程已设置 `MANAGEMENT_PASSWORD`，插件会在前者为空时复用它。请通过服务的环境变量或密钥配置注入，保持本地管理访问即可。
2. 重启 CPA。在同一 CPA 实例的管理中心打开 **CPA 额度历史**，也可直接访问 `/v0/resource/plugins/cpa-quota-history/dashboard`。
3. 从同源 CPA 管理中心打开看板时，如果登录时勾选了「记住密码」，看板会自动连接。也可以手动输入管理密钥，手动输入的密钥只在当前页面内存中使用。后台采集会在关闭页面后继续运行。

### Docker Compose

在一个新的部署目录放置 `compose.yaml`、`config.yaml` 和 `.env`。以下示例把容器的 8317 端口映射到宿主机的 8318，可与本机运行的 CPA 并行使用。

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

生成管理密钥，把已校验的安装包解压到 `plugins`，然后启动容器。

```bash
mkdir -p auths plugins
(umask 077; printf 'CPA_MANAGEMENT_PASSWORD=%s\n' "$(openssl rand -hex 24)" > .env)
unzip cpa-quota-history_0.1.2_linux_amd64.zip -d plugins
docker compose up -d
```

用 `.env` 中的管理密钥登录 [管理中心](http://127.0.0.1:8318/management.html)，然后打开 **CPA 额度历史**。`MANAGEMENT_PASSWORD` 同时用于插件后台采集，采集始终访问容器自己的 `127.0.0.1:8317`。账号凭证保存在宿主机的 `auths/`，额度数据库保存在 `plugins/cpa-quota-history-data/history.sqlite3`。

在 ARM64 主机上，把 Compose 中的 `platform` 改为 `linux/arm64`，并解压 `cpa-quota-history_0.1.2_linux_arm64.zip`。

如果临时新建 OAuth 凭证，请按 [CPA 官方 Docker Compose 文档](https://help.router-for.me/docker/docker-compose) 映射需要的回调端口。已运行 CPA 容器的用户可以在现有配置中启用插件、挂载安装包和历史库目录，并将 `CPA_QUOTA_MANAGEMENT_KEY` 设为该实例现有的管理密钥。

## 可选配置

| 环境变量 | 默认值 | 用途 |
| --- | --- | --- |
| `CPA_QUOTA_LOCAL_URL` | `http://127.0.0.1:8317` | CPA 的本机 HTTP 地址，仅接受回环 IP。反向代理终止 TLS 时，填写 CPA 内部 HTTP 地址。 |
| `CPA_QUOTA_HISTORY_DB` | `plugins/cpa-quota-history-data/history.sqlite3` | 历史库路径。相对路径从 CPA 工作目录解析。Docker 部署时，把数据库所在目录挂载到持久卷。 |
| `CPA_QUOTA_INTERVAL_SECONDS` | `300` | 采集间隔，支持 300–86400 秒。 |

在看板点击「立即采集」可提前查询所有支持的账号。若已有采集在运行，看板会等待该轮结果。下一轮定时采集从本轮结束后开始计时。

## 数据与权限

- 插件通过本机 CPA 管理 API 读取 Codex 与 Claude 的 OAuth 凭证列表，由 CPA 使用选定凭证请求上游额度接口。看板读取账号和历史数据需要 CPA 管理鉴权。
- 插件对额度做只读采集。SQLite 存储账号显示名称、额度快照与历史。管理密钥和 OAuth Token 不入库。看板中输入的管理密钥仅保留在当前页面内存。
- 额度回升是一次采样结果，可能来自不同的上游变化。历史数据从启用后开始记录，当前版本不导入原 Streamlit 数据库。重建凭证导致 `auth_index` 变化时会开始新的历史序列。
- 如果后台管理鉴权失败，插件会停止重试。确认服务使用的管理密钥后重启 CPA。

## 从源码构建

使用 Go 1.26.10 和 C 编译器。在 Linux 构建环境中运行：

```bash
CGO_ENABLED=1 go test -buildvcs=false ./...
CGO_ENABLED=1 go build -buildvcs=false -trimpath -buildmode=c-shared \
  -ldflags="-s -w" -o cpa-quota-history.so .
```

使用 Linux 版 CLIProxyAPI v8.1.11 运行集成检查。脚本使用独立配置和测试数据。

```bash
./smoke.sh /path/to/cli-proxy-api ./cpa-quota-history.so
node verify-ui.mjs
```

## 发布

[Release plugin 工作流](.github/workflows/release.yml)在六个目标平台上构建插件，并用 CLIProxyAPI v8.1.11 运行加载测试。Linux 构建额外检查 glibc 2.34 的兼容性。手动运行工作流可以预先验证构建和打包。推送 `v<版本>` 标签后，GoReleaser 会把六个安装包和商店需要的 `checksums.txt` 放到同一个 Release。

## 致谢

本插件源自 [codex-usage-ui](https://github.com/onewesong/codex-usage-ui)。原生插件 ABI 参考 [CLIProxyAPI v8.1.11 的示例](https://github.com/router-for-me/CLIProxyAPI/tree/v8.1.11/examples/plugin/management-api)，对应许可声明见 [NOTICE-CPA-ABI.txt](NOTICE-CPA-ABI.txt)。
