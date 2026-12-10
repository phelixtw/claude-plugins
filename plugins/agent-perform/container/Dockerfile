# The agent-perform dashboard (ap dashboard --serve) as a container image.
# Build context: plugins/agent-perform. The plugin's SessionStart hook runs it under Podman or Docker.
FROM docker.io/library/golang:1.27-bookworm AS build
WORKDIR /src
COPY go/go.mod go/go.sum ./
RUN go mod download
COPY go/ ./
COPY .claude-plugin/plugin.json /plugin.json
RUN go test ./internal/dash -run 'TestBirthTimeInContainer|TestPageRoutes' \
 && CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X main.version=$(sed -n 's/.*"version": "\(.*\)".*/\1/p' /plugin.json)" -o /out/ap ./cmd/ap

FROM docker.io/library/node:22-bookworm-slim
ARG CLAUDE_CODE_VERSION=2.1.332
# Security-Scan fails on fixable HIGH/CRITICAL findings: take Debian's security updates, and drop npm
# (bundled with the node image, unused once claude is installed) with its dependencies.
RUN apt-get update \
 && apt-get upgrade -y \
 && apt-get install -y --no-install-recommends ca-certificates git tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && git config --system safe.directory '*' \
 && npm install -g --no-audit --no-fund "@anthropic-ai/claude-code@${CLAUDE_CODE_VERSION}" \
 && npm cache clean --force \
 && rm -rf /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/corepack \
      /usr/local/bin/npm /usr/local/bin/npx /usr/local/bin/corepack
COPY --from=build /out/ap /opt/agent-perform/bin/ap
COPY scripts/ /opt/agent-perform/scripts/
COPY .claude-plugin/plugin.json /opt/agent-perform/.claude-plugin/plugin.json
# claude -p (the optimize page) keeps its own config here, away from the Mac's ~/.claude hooks and plugins.
ENV AP_CONTAINER=1 AP_LISTEN_HOST=0.0.0.0 CLAUDE_CONFIG_DIR=/var/lib/agent-perform/claude \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 DISABLE_AUTOUPDATER=1
EXPOSE 8787
ENTRYPOINT ["/opt/agent-perform/bin/ap", "dashboard", "--serve"]
CMD ["8787"]
