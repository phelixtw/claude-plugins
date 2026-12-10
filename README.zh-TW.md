[English](README.md) | 繁體中文

# phelix-plugins

兩個 Claude Code plugin：一個幫你控管 context 的花費，一個把 code review 變成一張可以點的架構圖。兩者的主要功能都在容器中執行，需要 Docker 或 Podman。

## 需求

- Claude Code。
- 安裝並啟動 Docker Desktop 或 Podman。如果兩者都有安裝，plugin 會使用 Podman。
  - Podman：執行 `brew install podman`，再執行 `podman machine init` 和 `podman machine start`。
  - Docker Desktop：從 https://www.docker.com/products/docker-desktop/ 安裝後開啟 App。
- agent-perform：需要 Apple Silicon 的 Mac，且 port 8787 必須可用。Dashboard 容器映像檔為 `ghcr.io/phelixtw/agent-perform-dashboard:<plugin version>`，支援 `linux/arm64`。
- archify-review：需要 macOS 或 Linux，架構為 `arm64` 或 `amd64`。報告工具會在 `ghcr.io/phelixtw/archify-review:<plugin version>` 中執行，支援 `linux/arm64` 和 `linux/amd64`。Repository 和輸出檔案必須放在家目錄、目前資料夾或 `TMPDIR` 底下，容器才能存取。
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

4. 選擇性步驟：先下載映像檔，避免第一次使用時等待：

   ```
   podman pull ghcr.io/phelixtw/agent-perform-dashboard:2.1.8
   podman pull ghcr.io/phelixtw/archify-review:2.10.0
   ```

   如果使用 Docker，請改用 `docker pull`。

5. 啟動新的 Claude Code session。agent-perform 會在這時啟動 dashboard 容器；如果還沒有映像檔，就會下載該 plugin 版本的映像檔。archify-review 則會在第一次執行時下載映像檔。
6. 確認 plugin 可用：
   - agent-perform：執行 `/agent-perform:setup`。這會檢查容器引擎、dashboard 和 `bin/ap`。你也可以確認 `curl -s -D - -o /dev/null http://localhost:8787/health` 回傳 `X-AP-Container: 1`、`podman ps` 或 `docker ps` 列出 `agent-perform-dashboard`，並確認瀏覽器能開啟 `http://localhost:8787`。
   - archify-review：執行 `podman run --rm ghcr.io/phelixtw/archify-review:2.10.0 doctor`（或把 `podman` 換成 `docker`）；最後應顯示 `Archify is ready.`。接著在 repository 中執行 `/archify-review <commit sha>`。

## 更新

在 Claude Code 執行以下指令，然後啟動新的 session：

```
/plugin marketplace update phelix-plugins
/plugin update agent-perform@phelix-plugins
/plugin update archify-review@phelix-plugins
```

agent-perform 會在新 session 開始時，以新 plugin 版本的映像檔替換 dashboard 容器。archify-review 則會在下次執行時使用新映像檔。確認更新沒問題後，可用 `podman image prune` 或 `docker image prune -a` 移除舊映像檔。

## 回復上一版

不降級 plugin，也可以改用前一版容器映像檔：

- agent-perform：把映像檔 tag 寫入 `~/.config/agent-perform/image`，再用 `podman rm -f agent-perform-dashboard` 移除執行中的容器，並啟動新的 Claude Code session。刪除該檔案即可恢復使用 plugin 版本對應的映像檔。2.1.8 是第一個容器版本；更早的容器 tag 可能還不存在。請見[可用的 tag](https://github.com/phelixtw/claude-plugins/pkgs/container/agent-perform-dashboard)。
- archify-review：把前一版映像檔 tag 寫入 `~/.config/archify-review/image`，下次執行時就會生效。刪除該檔案即可恢復使用 plugin 版本對應的映像檔。

## agent-perform

顯示在 Claude Code 輸入框上方的 Claude Mod，打字時就看得到 context 用了多少、Cache 還剩多久、這個回合漲了多少。超過 30% 時可一鍵執行 `/clear`、`/compact`、`/recap`；前景的 `sleep` 輪詢會被擋下，因為每檢查一次就會重讀整份 context。本機 dashboard 位於 `localhost:8787`，可細看每個對話和回合，找出異常的 token 花費。只有 dashboard 在容器中執行：`ghcr.io/phelixtw/agent-perform-dashboard:<plugin version>`（`linux/arm64`）。Claude Mod、hooks 和 `bin/ap` 則在 Apple Silicon Mac 上的 Claude Code 中執行。

![輸入框上方的 Claude Mod](plugins/agent-perform/readme-assets/08-mod.gif)

[完整說明](plugins/agent-perform/README.zh-TW.md) · 需要 Apple Silicon 的 Mac · 介面為繁體中文

## archify-review

把一個 commit、一段 commit 範圍或一張 Jira 票的改動，整理成可互動的 HTML 報告：包含改動架構圖、逐條路徑的淨 diff、diff 上標示每個改動函式的測試覆蓋及 Given / When / Then 案例、重新載入後仍保留的已讀勾選，以及可複製 AI prompt 的 Code Review / Security / Code Smell 待辦。所有報告工具都在容器中執行：`ghcr.io/phelixtw/archify-review:<plugin version>`（`linux/arm64`、`linux/amd64`）。不必在主機安裝 code-review-graph、Chrome 或 Go。

![標在 diff 上的測試覆蓋](plugins/archify-review/readme-assets/06-hops.gif)

**[線上試玩](https://phelixtw.github.io/claude-plugins/demo/zh-TW/)**：一份 Flutter 官方 repo 公開 PR 的報告，不用安裝。 · [完整說明](plugins/archify-review/README.zh-TW.md)

## 授權

MIT。archify-review 以開源的 [archify](https://github.com/tt-a1i/archify) 為基礎，見[它的 LICENSE](plugins/archify-review/LICENSE) 與 [THIRD_PARTY_NOTICES](plugins/archify-review/skills/archify-review/THIRD_PARTY_NOTICES.md)。
