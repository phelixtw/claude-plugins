#!/bin/sh
# archify <args>, review-kit <args> or code-review-graph <args>; bare args go to archify.
case "${1:-}" in
  archify) shift; exec node /opt/archify-review/skills/archify-review/bin/archify.mjs "$@" ;;
  review-kit) shift; exec /usr/local/bin/review-kit "$@" ;;
  code-review-graph) shift; exec /usr/local/bin/code-review-graph "$@" ;;
  *) exec node /opt/archify-review/skills/archify-review/bin/archify.mjs "$@" ;;
esac
