[English](README.md) | 繁體中文

# phelix-plugins

兩個 Claude Code plugin：一個幫你控管 context 的花費，一個把 code review 變成一張可以點的架構圖。兩者的主要功能都在 container 中執行，需要 Docker 或 Podman。

## 需求

- Claude Code。
- 安裝並啟動 Docker Desktop 或 Podman。如果兩者都有安裝，plugin 會使用 Podman。
  - Podman：執行 `brew install podman`，再執行 `podman machine init` 和 `podman machine start`。
  - Docker Desktop：從 https://www.docker.com/products/docker-desktop/ 安裝後開啟 App。
- agent-perform：需要 Apple Silicon 的 Mac，且 port 8787 必須可用。Dashboard container image 為 `ghcr.io/phelixtw/agent-perform-dashboard:<plugin version>`，支援 `linux/arm64`。
- archify-review：需要 macOS 或 Linux，架構為 `arm64` 或 `amd64`。報告工具會在 `ghcr.io/phelixtw/archify-review:<plugin version>` 中執行，支援 `linux/arm64` 和 `linux/amd64`。Repository 和輸出檔案必須放在家目錄、目前資料夾或 `TMPDIR` 底下，container 才能存取。
- 在 macOS 上，請保留 Docker Desktop 或 Podman 預設的 `/Users` 檔案分享設定。

## 安裝

1. 安裝並啟動 Docker Desktop 或 Podman。
2. 在 Claude Code 加入 marketplace：

   ```
   /plugin marketplace add phelixtw/claude-plugins
   ```

3. 安裝一個或兩個 plugin：

   ```
   /plugin install agent-perform@phelix-plugins
   /plugin install archify-review@phelix-plugins
   ```

4. 選擇性步驟：先下載 image，避免第一次使用時等待：

   ```
   podman pull ghcr.io/phelixtw/agent-perform-dashboard:2.1.10
   podman pull ghcr.io/phelixtw/archify-review:2.10.3
   ```

   如果使用 Docker，請改用 `docker pull`。

5. 啟動新的 Claude Code session。agent-perform 會在這時啟動 dashboard container；如果還沒有 image，就會下載該 plugin 版本的 image。archify-review 則會在第一次執行時下載 image。
6. 確認 plugin 可用：
   - agent-perform：執行 `/agent-perform:setup`。這會檢查 container engine、dashboard 和 `bin/ap`。你也可以確認 `curl -s -D - -o /dev/null http://localhost:8787/health` 回傳 `X-AP-Container: 1`、`podman ps` 或 `docker ps` 列出 `agent-perform-dashboard`，並確認瀏覽器能開啟 `http://localhost:8787`。
   - archify-review：執行 `podman run --rm ghcr.io/phelixtw/archify-review:2.10.3 doctor`（或把 `podman` 換成 `docker`）；最後應顯示 `Archify is ready.`。接著在 repository 中執行 `/archify-review <commit sha>`。

## 更新

請在 Claude Code 執行以下指令：

```
/plugin marketplace update phelix-plugins
/plugin update agent-perform@phelix-plugins
/plugin update archify-review@phelix-plugins
```

更新 agent-perform 後，請結束所有正在執行的 Claude Code session，再重新啟動。更新前啟動的 session 仍使用舊版 plugin；使用 `/clear` 或 session 整理內容時，舊版可能會停止新版 Dashboard。重新啟動 session 時，agent-perform 會以新版 plugin 的 image 取代 Dashboard container。archify-review 會在下次執行時使用新版 image。

確認更新正常後，可用 `podman image prune` 或 `docker image prune -a` 移除舊 image。

## 回復版本

若要回復 agent-perform Dashboard 而不降級 plugin，請在 `~/.config/agent-perform/image` 指定完整 image 參照，移除 container，再啟動新的 Claude Code session：

```
mkdir -p ~/.config/agent-perform
echo ghcr.io/phelixtw/agent-perform-dashboard:2.1.7 > ~/.config/agent-perform/image
podman rm -f agent-perform-dashboard
```

此版本僅為範例；請到[套件頁面](https://github.com/phelixtw/claude-plugins/pkgs/container/agent-perform-dashboard)查看實際標籤。2.1.10 是第一個 container 版本，因此目前可能還沒有更舊的 container 標籤。

若要回復 archify-review 而不降級 plugin，請在 `~/.config/archify-review/image` 指定完整 image 參照；下次執行時生效：

```
mkdir -p ~/.config/archify-review
echo ghcr.io/phelixtw/archify-review:2.9.0 > ~/.config/archify-review/image
```

此版本僅為範例；請到[套件頁面](https://github.com/phelixtw/claude-plugins/pkgs/container/archify-review)查看實際標籤。刪除此 image 設定檔，即可改回使用 plugin 版本。

## agent-perform

顯示在 Claude Code 輸入框上方的 Claude Mod，打字時就看得到 context 用了多少、Cache 還剩多久、這個回合漲了多少。超過 30% 時可一鍵執行 `/clear`、`/compact`、`/recap`；前景的 `sleep` 輪詢會被擋下，因為每檢查一次就會重讀整份 context。本機 dashboard 位於 `localhost:8787`，可細看每個對話和回合，找出異常的 token 花費。只有 dashboard 在 container 中執行：`ghcr.io/phelixtw/agent-perform-dashboard:<plugin version>`（`linux/arm64`）。Claude Mod、hooks 和 `bin/ap` 則在 Apple Silicon Mac 上的 Claude Code 中執行。

![輸入框上方的 Claude Mod](plugins/agent-perform/readme-assets/08-mod.gif)

[完整說明](plugins/agent-perform/README.zh-TW.md) · 需要 Apple Silicon 的 Mac · 介面為繁體中文

## archify-review

把一個 commit、一段 commit 範圍或一張 Jira 票的改動，整理成可互動的 HTML 報告：包含改動架構圖、逐條路徑的淨 diff、diff 上標示每個改動函式的測試覆蓋及 Given / When / Then 案例、重新載入後仍保留的已讀勾選，以及可複製 AI prompt 的 Code Review / Security / Code Smell 待辦。所有報告工具都在 container 中執行：`ghcr.io/phelixtw/archify-review:<plugin version>`（`linux/arm64`、`linux/amd64`）。不必在主機安裝 code-review-graph、Chrome 或 Go。

![標在 diff 上的測試覆蓋](plugins/archify-review/readme-assets/06-hops.gif)

**[線上試玩](https://phelixtw.github.io/claude-plugins/demo/zh-TW/)**：一份 Flutter 官方 repo 公開 PR 的報告，不用安裝。 · [完整說明](plugins/archify-review/README.zh-TW.md)

## 常見問題

**這些 plugin 需要 Docker 或 Podman 嗎？** 需要。使用任一 plugin 前，請先安裝並啟動其中一種。如果兩者都有安裝，plugin 會使用 Podman。

**為什麼第一次執行要等一段時間？** 因為需要下載 image：dashboard 約 800 MB，archify-review 約 1.6 GB。你可以在安裝步驟中先下載 image。

**已安裝 container engine，但 dashboard 無法啟動或 archify-review 停止了，該怎麼辦？** 執行 `podman machine start` 或開啟 Docker Desktop，接著啟動新的 Claude Code session 或重試。

**為什麼 archify-review 看不到我的 repository 或報告？** 它的 container 只能存取家目錄、目前資料夾或 `TMPDIR` 底下的檔案。請將檔案移到其中一處。

**agent-perform 能在 Intel Mac 上使用嗎？** 不行。它的 `bin/ap` 元件僅支援 Apple Silicon。archify-review 則透過 `linux/amd64` image 支援 Intel Mac。

**archify-review 能在 Windows 上使用嗎？** Windows 尚未測試。使用 Docker 的 WSL 應可執行 archify-review，但僅限 archify-review。

**dashboard 會在哪裡監聽？container 可以看到哪些內容？** 它只會在 `127.0.0.1` 上監聽。它可以存取 `~/.claude`（讀寫）、存在時的 `~/Gits`、`~/.gitconfig`（唯讀），以及 `~/.claude` 以外、由其符號連結指向的資料夾（唯讀）。

**dashboard 可以使用其他連接埠嗎？** 可以，請參閱[更換 dashboard 的連接埠](plugins/agent-perform/README.zh-TW.md#更換-dashboard-的連接埠)。

## 授權

MIT。archify-review 以開源的 [archify](https://github.com/tt-a1i/archify) 為基礎，見[它的 LICENSE](plugins/archify-review/LICENSE) 與 [THIRD_PARTY_NOTICES](plugins/archify-review/skills/archify-review/THIRD_PARTY_NOTICES.md)。
