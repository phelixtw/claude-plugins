English | [繁體中文](README.zh-TW.md)

# phelix-plugins

Two Claude Code plugins: one tracks context use; the other turns code reviews into interactive diagrams. Their heavy parts run in Docker or Podman containers.

## Requirements

- Claude Code.
- Docker Desktop or Podman, installed and running. If both are installed, the plugins use Podman.
  - Podman: `brew install podman`, then `podman machine init` and `podman machine start`.
  - Docker Desktop: install from https://www.docker.com/products/docker-desktop/ and open the app.
- agent-perform: Apple Silicon Mac; port 8787 must be free. Dashboard image: `ghcr.io/phelixtw/agent-perform-dashboard:<plugin version>` (`linux/arm64`).
- archify-review: macOS or Linux (`arm64` or `amd64`). Report tools run in `ghcr.io/phelixtw/archify-review:<plugin version>` (`linux/arm64`, `linux/amd64`). Keep repositories and output files under your home folder, the current folder, or `TMPDIR`.
- On macOS, keep Docker Desktop or Podman's default `/Users` file sharing enabled.

## Install

1. Install and start Docker Desktop or Podman.
2. Add the marketplace in Claude Code:

   ```
   /plugin marketplace add phelixtw/claude-plugins
   ```

3. Install either or both plugins:

   ```
   /plugin install agent-perform@phelix-plugins
   /plugin install archify-review@phelix-plugins
   ```

4. Optional: pull the images ahead of time:

   ```
   podman pull ghcr.io/phelixtw/agent-perform-dashboard:2.1.10
   podman pull ghcr.io/phelixtw/archify-review:2.10.1
   ```

   Use `docker pull` if you use Docker.

5. Start a new Claude Code session. agent-perform starts its dashboard container then, pulling its plugin version's image if needed. archify-review pulls its image on first use.
6. Check the plugins:
   - agent-perform: run `/agent-perform:setup` to check the engine, dashboard and `bin/ap`. You can also check that `curl -s -D - -o /dev/null http://localhost:8787/health` returns `X-AP-Container: 1`, `podman ps` or `docker ps` lists `agent-perform-dashboard`, and `http://localhost:8787` opens in your browser.
   - archify-review: run `podman run --rm ghcr.io/phelixtw/archify-review:2.10.1 doctor` (or use `docker`); it should end with `Archify is ready.` Then run `/archify-review <commit sha>` in a repository.

## Update

Run these commands in Claude Code:

```
/plugin marketplace update phelix-plugins
/plugin update agent-perform@phelix-plugins
/plugin update archify-review@phelix-plugins
```

After updating agent-perform, quit every running Claude Code session and start new ones. A session started before the update still runs the old plugin and can stop the new dashboard when you use `/clear` or the session compacts. agent-perform replaces its dashboard container with the new plugin version's image when a new session starts. archify-review uses the new image on its next run.

Once you're happy with the update, remove old images with `podman image prune` or `docker image prune -a`.

## Roll back

To roll back agent-perform's dashboard without downgrading the plugin, pin a full image reference in `~/.config/agent-perform/image`, remove the container, then start a new Claude Code session:

```
mkdir -p ~/.config/agent-perform
echo ghcr.io/phelixtw/agent-perform-dashboard:2.1.7 > ~/.config/agent-perform/image
podman rm -f agent-perform-dashboard
```

The version shown is an example; list real tags on the [package page](https://github.com/phelixtw/claude-plugins/pkgs/container/agent-perform-dashboard). Version 2.1.10 is the first container version, so an older container tag may not exist yet.

To roll back archify-review without downgrading the plugin, pin a full image reference in `~/.config/archify-review/image`. It takes effect on the next run:

```
mkdir -p ~/.config/archify-review
echo ghcr.io/phelixtw/archify-review:2.9.0 > ~/.config/archify-review/image
```

This version is an example; list real tags on the [package page](https://github.com/phelixtw/claude-plugins/pkgs/container/archify-review). Delete the image file to follow the plugin version again.

## agent-perform

A Claude Mod above the Claude Code prompt that shows context use, Cache time remaining and this turn's context growth as you type. Past 30%, it offers one-click `/clear`, `/compact` and `/recap`, and blocks foreground `sleep` polling that rereads the full context each time. Its local dashboard at `localhost:8787` helps find abnormal token use by conversation and turn. Only the dashboard runs in a container: `ghcr.io/phelixtw/agent-perform-dashboard:<plugin version>` (`linux/arm64`). Claude Mod, hooks and `bin/ap` run inside Claude Code on an Apple Silicon Mac.

![The Claude Mod above the prompt](plugins/agent-perform/readme-assets/08-mod.gif)

[Read more](plugins/agent-perform/README.md) · Apple Silicon macOS · UI in Traditional Chinese

## archify-review

Reviews a commit, commit range or Jira ticket's commits in an interactive HTML report. It includes a change architecture diagram, net diffs per flow, test coverage and Given / When / Then cases for changed functions, review checkboxes that persist after reload, and Code Review / Security / Code Smell TODOs with copyable AI prompts. All report tools run in `ghcr.io/phelixtw/archify-review:<plugin version>` (`linux/arm64`, `linux/amd64`). No need to install code-review-graph, Chrome or Go on the host.

![Test coverage on the diff](plugins/archify-review/readme-assets/en/06-hops.gif)

**[Try the live demo](https://phelixtw.github.io/claude-plugins/demo/)**, a review of a public flutter/packages PR, no install needed. · [Read more](plugins/archify-review/README.md)

## FAQ

**Do these plugins need Docker or Podman?** Yes. Install and start one before using either plugin. If both are installed, the plugins use Podman.

**Why does the first run take a while?** It downloads an image: about 800 MB for the dashboard or 1.6 GB for archify-review. You can pull images ahead of time in the Install steps.

**The engine is installed, but the dashboard does not start or archify-review stops. What should I do?** Run `podman machine start` or open Docker Desktop, then start a new Claude Code session or retry.

**Why can't archify-review see my repository or report?** Its container can access files under your home folder, the current folder or `TMPDIR`. Move them there.

**Does agent-perform work on an Intel Mac?** No. Its `bin/ap` component is Apple Silicon only. archify-review supports Intel Macs through its `linux/amd64` image.

**Does archify-review work on Windows?** Windows is not tested. WSL with Docker should work for archify-review only.

**Where does the dashboard listen, and what can its container see?** It listens only on `127.0.0.1`. It can see `~/.claude` (read/write), `~/Gits` if it exists, `~/.gitconfig` (read-only), and folders outside `~/.claude` that its symlinks point to (read-only).

**Can the dashboard use another port?** Yes. See [Change the dashboard's port](plugins/agent-perform/README.md#change-the-dashboards-port) for the steps.

## License

MIT. archify-review is based on the open-source [archify](https://github.com/tt-a1i/archify); see [its LICENSE](plugins/archify-review/LICENSE) and [THIRD_PARTY_NOTICES](plugins/archify-review/skills/archify-review/THIRD_PARTY_NOTICES.md).

## Publishing the images (maintainers)

Merging a pull request does not publish the container images. Because the plugins start the image of their own version, run this after merging a change that bumps a plugin version, or users who update the plugin will not find its image:

1. On GitHub open the repository's **Actions** tab, pick the **CI** workflow on the left, press **Run workflow**, keep **Branch: main**, and press the green **Run workflow** button. There is nothing to fill in.
2. The run tests, builds and scans every image first. It then pushes each image under `<plugin version>-<arch>` and joins the platforms under `<plugin version>` and `latest`. A version that is already published is never overwritten.
