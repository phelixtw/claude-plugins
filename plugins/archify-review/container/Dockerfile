# archify-review's report tools (archify.mjs, review-kit, code-review-graph) and headless Chromium,
# run by the skill's bin/archify and bin/review-kit launchers under Podman or Docker.
# Build context: plugins/archify-review.
FROM docker.io/library/golang:1.27-bookworm AS build
COPY skills/archify-review/ /src/
WORKDIR /src/tools/review-kit
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/review-kit .

FROM docker.io/library/node:22-bookworm-slim
ARG CODE_REVIEW_GRAPH_VERSION=2.4.0
# Security-Scan fails on fixable HIGH/CRITICAL findings: take Debian's security updates, keep the venv's
# setuptools current, drop pip once code-review-graph is in (its vendored pkg_resources is flagged), and
# drop npm (bundled with the node image, unused here) with its dependencies.
RUN apt-get update \
 && apt-get upgrade -y \
 && apt-get install -y --no-install-recommends ca-certificates git chromium fonts-noto-cjk python3 python3-venv tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && rm -rf /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/corepack \
      /usr/local/bin/npm /usr/local/bin/npx /usr/local/bin/corepack \
 && python3 -m venv /opt/code-review-graph \
 && /opt/code-review-graph/bin/pip install --no-cache-dir --upgrade pip setuptools \
 && /opt/code-review-graph/bin/pip install --no-cache-dir "code-review-graph==${CODE_REVIEW_GRAPH_VERSION}" \
 && /opt/code-review-graph/bin/python -m pip uninstall -y -q pip \
 && ln -s /opt/code-review-graph/bin/code-review-graph /usr/local/bin/code-review-graph \
 && git config --system safe.directory '*'
# The plugin's own layout: archify.mjs reads the plugin version from skills/../../.claude-plugin/plugin.json
# and stamps it on every viewer it builds.
COPY .claude-plugin/plugin.json /opt/archify-review/.claude-plugin/plugin.json
COPY skills/archify-review/ /opt/archify-review/skills/archify-review/
COPY --from=build /out/review-kit /usr/local/bin/review-kit
COPY container/entry.sh /usr/local/bin/archify-entry
# archify.mjs calls bin/review-kit, which picks bin/review-kit-linux-<arch>: the one built above.
RUN ln -s /usr/local/bin/review-kit "/opt/archify-review/skills/archify-review/bin/review-kit-linux-$(dpkg --print-architecture)"
# The launchers use this image only when its archify-review.version label matches the plugin's version;
# the build sets it with --label, since a LABEL from an ARG is served stale from the layer cache.
# Chromium runs as root in the container, which its sandbox refuses; the container is the sandbox.
# Inside the image the launchers run the tools directly: there is no engine to start a container with.
ENV ARCHIFY_CHROME=/usr/bin/chromium ARCHIFY_CHROME_NO_SANDBOX=1 ARCHIFY_NO_CONTAINER=1
ENTRYPOINT ["/usr/local/bin/archify-entry"]
