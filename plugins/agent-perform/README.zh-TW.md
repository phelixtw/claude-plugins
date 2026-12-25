[English](README.md) | 繁體中文

# agent-perform

agent-perform 是一個 Claude Code 的 Claude Mod。它顯示在輸入框上方，讓你隨時看到 context 用了多少、Cache 還剩多久、這個回合 context 漲了多少，幫你控管 context 的支出，養成好習慣。

它同時附一個本機 Dashboard（`localhost:8787`），可以細看每一個對話、每一個回合，找出異常的 token 花費出在哪裡。一切都在本機讀你的 transcript。

![輸入框上方的 Claude Mod](readme-assets/08-mod.gif)

## 安裝

1. 安裝並啟動 Docker Desktop 或 Podman。如果兩者都有安裝，plugin 會使用 Podman。
2. 加入 marketplace：

   ```
   /plugin marketplace add phelixtw/claude-plugins
   ```

3. 安裝 plugin：

   ```
   /plugin install agent-perform@phelix-plugins
   ```

4. 啟動新的 session。SessionStart hook 會啟動 `agent-perform-dashboard` container；如果尚未下載該 plugin 版本的 image，也會一併下載。Dashboard 會在 `http://localhost:8787` 提供服務。
5. 執行 `/agent-perform:setup`。它會檢查 container engine、dashboard 和 `bin/ap`。你也可以在瀏覽器開啟 `http://localhost:8787` 確認。
   如果要使用 Optimize 頁面的 Run 按鈕，請建立 token，並傳給 dashboard container。

   1. 在 Mac 上執行：
      ```sh
      claude setup-token
      ```
      瀏覽器會開啟並顯示以 `sk-ant-oat` 開頭的 token。這會使用你的 Claude 訂閱，請像密碼一樣保管。
   2. 建立名為 `agent-perform-claude-token` 的 Podman secret。執行：
      ```sh
      podman secret create agent-perform-claude-token -
      ```
      貼上 token 後按 Enter，再按 Ctrl-D。從鍵盤輸入可避免 token 出現在 shell history。
   3. 移除 dashboard container，然後啟動新的 Claude Code session：
      ```sh
      podman rm -f agent-perform-dashboard
      ```

   plugin 會將 Podman secret 作為 `CLAUDE_CODE_OAUTH_TOKEN` 傳給 container，因此 `podman inspect` 不會顯示 token。

   如果使用 Docker，請在啟動 Claude Code 的環境中設定 `AGENT_PERFORM_CLAUDE_TOKEN`，而不是直接設定 `CLAUDE_CODE_OAUTH_TOKEN`，因為在 Mac 上設定後也會改變 Claude Code 自己的登入。plugin 會將它以 `CLAUDE_CODE_OAUTH_TOKEN` 傳給 container。一般的 `docker run` 沒有 secrets，因此這台 Mac 上的 `docker inspect` 會顯示 token。接著執行 `docker rm -f agent-perform-dashboard`，再啟動新的 session。

**介面為繁體中文。** Claude Mod 和 dashboard 的所有文字都是繁體中文。

**僅支援 Apple Silicon 的 macOS。** `bin/ap` 僅支援 darwin/arm64。

## 更新與回復版本

請在 Claude Code 執行：

```
/plugin marketplace update phelix-plugins
/plugin update agent-perform@phelix-plugins
```

更新後，請結束所有正在執行的 Claude Code session，再重新啟動。更新前啟動的 session 仍使用舊版 plugin；使用 `/clear` 或 session 整理內容時，舊版可能會停止新版 Dashboard。session 啟動時，plugin 會以已安裝版本的 image 取代 Dashboard container。確認更新正常後，可用 `podman image prune` 或 `docker image prune -a` 移除舊 image。

若要更換 token，請移除並重新建立 `agent-perform-claude-token` 這個 Podman secret，再執行 `podman rm -f agent-perform-dashboard`，並啟動新的 session。

若要回復 Dashboard 而不降級 plugin，請將完整 image 參照寫入 `~/.config/agent-perform/image`，移除 container，再啟動新 session：

```
mkdir -p ~/.config/agent-perform
echo ghcr.io/phelixtw/agent-perform-dashboard:2.1.7 > ~/.config/agent-perform/image
podman rm -f agent-perform-dashboard
```

此版本僅為範例；實際標籤請見[套件頁面](https://github.com/phelixtw/claude-plugins/pkgs/container/agent-perform-dashboard)。2.1.10 是第一個 container 版本，因此目前可能還沒有更舊的 container 標籤。刪除設定檔即可改回使用 plugin 版本。

## 更換 dashboard 的連接埠

1. 選擇 1024 到 65535 之間的連接埠，預設值是 8787。
2. 可將連接埠寫入 `~/.config/agent-perform/port`：
   ```sh
   mkdir -p ~/.config/agent-perform && echo 9100 > ~/.config/agent-perform/port
   ```
   或在啟動 Claude Code 的環境中設定 `AGENT_PERFORM_PORT=9100`。環境變數的優先順序高於檔案。不是 1024 至 65535 的整數時，會忽略該值並改用下一個來源：環境變數、檔案，最後是 8787。
3. 移除正在執行的 container：
   ```sh
   podman rm -f agent-perform-dashboard
   ```
   如果使用 Docker，請改執行 `docker rm -f agent-perform-dashboard`。
4. 重新啟動 Claude Code session。SessionStart hook 會用新的連接埠啟動 container。請前往 `http://localhost:<port>` 開啟 dashboard。Claude Mod 中的連結也會使用相同的連接埠。
5. 健康檢查網址也要使用新的連接埠：`curl -s -D - -o /dev/null http://localhost:<port>/health`。

## Claude Mod：輸入框上方的即時數字

Claude Mod 在輸入框上方顯示即時數字和 Claude Code 正在做的事，Claude CLI 和 Claude Desktop 都看得到。數字在每個回合結束、額度變動時更新，另外每 30 秒刷新一次；正在做的事隨時更新。

- 第一列：模型與 effort、目前資料夾、5 小時與 7 天額度已用百分比和重置倒數。
- 第二列 `<id> › #N：`：點 `<id>` 開 Dashboard 的這個對話頁，點 `› #N` 開這個回合的 pipeline。量表與百分比是 context 用量，後面的 `+86k` 是本回合 context 增加多少，暴增時只有它變警示色。`◷` 是 Cache 還剩多久，過期時反白顯示 `◷ 已過期`。這個回合派了 subagent 時，接著顯示派給誰。花費與浪費改在 Dashboard 看。
- 第三列：Claude 工作時顯示正在做的事（思考、回覆、API、Hook、Read、Write、Bash、Agent，其他工具算 Agent 並標出工具名稱）、指令或路徑、已執行時間。同時有好幾件事在跑時顯示最新的一件和 `+N`，等你允許時顯示 `等待允許`。subagent 裡的動作前面標 `↳名稱`。閒置時改成淡色的最後一筆，也就是上一個回合最後做的事；這個對話還沒做過任何事時不顯示。

點第三列（或按 ctrl+x tab 再按 Enter）打開「執行歷史」panel：這個對話最近 500 筆，/clear 後重新開始。終端寬度 110 欄以上的全螢幕模式停靠在對話右側，其他時候出現在輸入框上方。每筆是時間、類別、指令和執行時間；執行時間綠色是成功，紅色是失敗、錯誤、被拒絕或中斷。打開時鍵盤直接交給 panel，焦點在最新一筆，↑↓ 移動，Enter 在 Dashboard 開那一筆：工具呼叫直接捲到那一列並顯示它的總花費，其他的開那個回合或那個 subagent 的頁面。按 Esc 或 panel 右上的 ✕ 關掉。打開時新進來的接在下面，已在畫面上的不會移動；panel 放滿後底部顯示 `↓ N 筆新`，往下一次捲一筆、數字跟著減少，按它直接跳到最新一筆。

## 它幫你養成的習慣

- **context 長了就整理。** Context 達 30% 以上時，Mod 多一列 `/clear`、`/compact`、`/recap`，點一下就執行，按 ✕ 可關掉。
- **看到警示色就停一下。** context 超過視窗 40%、Cache 剩不到 5 分鐘、本回合 context 暴增（是平常的 5 倍以上，且多出 50k 以上）時，那一格變警示色；Cache 過期時反白顯示 `◷ 已過期`。
- **趁 Cache 還在時接著做。** `◷` 倒數 Cache 還剩多久；過期後的第一次 API 呼叫要重寫整份 context。
- **不在前台空等。** 主對話用 `sleep` 前景輪詢會被擋下，Claude 改用 `run_in_background`（5 秒以內的 `sleep`、背景指令與 subagent 不受影響）。
- **閒置太久自動收尾（選用）。** 打開 `autoCompact` 後，context 在 60% 以上且閒置一小時，會先 `/recap` 再 compact。

## Dashboard：找出異常的 token 花費

Dashboard 在 `http://localhost:8787`，從總覽一路點到單一回合，看每個對話、每個回合花了多少、context 裡裝了什麼、哪裡多花了錢。

![總覽](readme-assets/overview.gif)

下面的畫面都是用虛構的 transcript 錄的，不是真實資料。

### 第一次打開，照這個順序看

1. **總覽**：先看頂端一句話，知道這段期間花了多少、有幾類問題。預設看近 90 天，右上可改成 7 天、30 天、本月、上個月或自選日期。
2. **一個主題頁**：點問題清單的某一列（例如 Context）。主題頁會把有這個問題的列排到最前面並標亮，其他列變淡。點進去的對話和回合也會帶著同一個聚焦。

   ![主題頁](readme-assets/topic.gif)

3. **對話與單日**：在總覽的每日一覽點某一天，再點某個對話，看逐回合的花費、最大 context、用了哪些工具，以及 Tag 標出的問題。
4. **單一回合**：點任一回合，看這個回合的花費、可以省的地方，以及 context window 裡裝了什麼（可依來源、依次數、依 API 呼叫切換）。

   ![從日期點到回合](readme-assets/drill.gif)

### 每一頁回答什麼問題

| 頁面 | 回答的問題 |
| --- | --- |
| 總覽 | 這段期間錢花在哪裡？有哪幾類問題？ |
| Context | 哪些對話或回合的 context 太長？ |
| 其他 Tag | 哪些臨時腳本、重複呼叫、撞到工具上限的呼叫多花了錢？ |
| 委派 | subagent 花了多少？划不划算？ |
| 模型 | 各模型花了多少？便宜的活有沒有被貴的模型做掉？ |
| 改動前後 | 我改了設定之後，花費有沒有變好？ |
| 最貴的回合 | 我打的哪幾句話用掉最多 token？ |
| 優化 | 我的 CLAUDE.md、rules、skills 和已裝 plugin 有沒有過時或互相矛盾的指示？（按下才跑 `/claude-api prompt-audit`，用訂閱額度，只給建議不改檔） |
| 怎麼算 | 每個數字怎麼來、何時更新、資料在哪個檔案？ |

![各頁一覽](readme-assets/pages.gif)

### 改了設定之後有沒有變好

改了 CLAUDE.md、裝了 skill 或換了模型之後，想知道有沒有省到錢，到「改動前後」。

1. 在圖上點改動那一天的長條，那一天立刻成為改動日。
2. 長條旁會跳出小卡片，顯示那天的每回合花費、回合數，以及偵測到的設定變更。
3. 「每一項改了多少」表格原地重算，不會重新載入頁面，更新時畫面變淡並顯示「更新中…」。每一列是一個指標，顯示改動前、改動後，以及差距是不是超出隨機波動。
4. 改動日前或後任一邊不足 7 天的資料時，頁面會說明資料不夠，不顯示表格。

頁尾會列出從 transcript 自動偵測到的設定變更（CLAUDE.md 改了哪幾行、裝或移除了哪些 skill 與 MCP、主要模型換了），任何一天都可以設成改動日。

![改動前後](readme-assets/verify.gif)

## 資料從哪來、存在哪

- Dashboard 在本機 container 中執行，只監聽 `127.0.0.1`。它可以存取 `~/.claude`（可讀寫）、存在時的 `~/Gits`、唯讀的 `~/.gitconfig`，以及 `~/.claude` 內 symlink 指向的外部資料夾（唯讀）。
- 對外連線只有一個，不帶對話內容：每天一次從 Anthropic 官方文件抓模型價格（失敗時每小時重試）。
- 「優化」頁按下時會跑 `claude -p`，用的是你的訂閱額度。Stop hook 在設定改變後會跑一次 `claude -p "/context"`，記下 context 各分類的大小。
- Dashboard 讀 Claude Code 自己的 transcript：`~/.claude/projects/<工作目錄>/<session id>.jsonl`，以及 `subagents/` 底下的檔案。plugin 不另存完整對話。
- plugin 自己寫的檔案（在 `~/.claude/` 下）只留數字和找回原文用的定位資訊，不存輸入文字。例外是 Dashboard 的頁面快取與解析快取，裡面有頁面上看得到的開頭文字。
- 能往回看多久取決於 Claude Code 的 `cleanupPeriodDays`（`~/.claude/settings.json`，預設 30 天，更舊的 session 會被刪）。要看更久，自己調大，例如 `{ "cleanupPeriodDays": 120 }`。plugin 不讀也不寫這個設定。
- Dashboard 的刪除按鈕會清掉該對話的委派紀錄，並把 transcript 移到垃圾桶。

## 常見問題

**`http://localhost:8787` 打不開，或 Claude Mod 沒出現。** 執行 `/agent-perform:setup`，它會檢查 container engine、dashboard 和 `bin/ap`。如果 dashboard 沒有啟動，請執行 `podman machine start` 或開啟 Docker Desktop，再啟動新的 session。

**我只能看到大約 30 天的資料。** 這是 `cleanupPeriodDays` 的預設值；請參考前一節。

**主要對話中的 `sleep` 輪詢被擋下。** 這是預期行為：每次前景輪詢都會呼叫 API，並重讀整份 context。請改用 `run_in_background`。5 秒或更短的 `sleep`、背景指令和 subagent 不受影響。

**我想檢查整套 Claude Code 設定。** `/agent-perform:doctor` 會唯讀檢查設定、CLAUDE.md、rules、skills、hooks、subagent 和 permissions，並列出可以調整的項目。

**為什麼 dashboard 第一次啟動要等一段時間？** 因為它會下載約 800 MB 的 image。你可以先執行 `podman pull ghcr.io/phelixtw/agent-perform-dashboard:2.1.10`（使用 Docker 時改用 `docker pull`）。

**如果沒有安裝 Podman 或 Docker 怎麼辦？** 請安裝並啟動其中一種，再啟動新的 Claude Code session。

**為什麼 Optimize 頁面的 Run 按鈕不能用？** Run 按鈕需要 Claude token。請依照「安裝」中的選擇性步驟建立 token，並傳給 dashboard。沒有 token 時，其他功能仍可使用，但按鈕會顯示錯誤。

**可以不用 8787 這個連接埠嗎？** 可以。請依照[更換 dashboard 的連接埠](#更換-dashboard-的連接埠)設定 1024 到 65535 之間的連接埠，然後重新啟動 dashboard。

## 需求

- Claude Code，以及已安裝並啟動的 Docker Desktop 或 Podman。如果兩者都有安裝，plugin 會使用 Podman。
- Apple Silicon 的 Mac（darwin/arm64）；`bin/ap` 僅支援這個平台。
- dashboard 使用的連接埠（預設為 8787，除非另有設定）必須可用。

## 進階

細節在 Dashboard 的「怎麼算」頁，這裡只列幾項。

- **自動 compact**：`plugin.json` 的 `userConfig.autoCompact`，預設關閉。開啟後，context 在 60% 以上且閒置一小時，會先 `/recap` 再 compact。
- **閒置釋放記憶體**：連續 5 分鐘沒有人開頁面，服務會把算好的頁面存到磁碟並重啟自己。頁面開著時每 3 分鐘自動重新整理，不看時請關掉分頁。
