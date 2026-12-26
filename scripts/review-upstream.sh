#!/bin/sh
set -eu
git fetch --no-tags https://github.com/compozy/kb.git refs/heads/main:refs/remotes/upstream/main
git log --oneline HEAD..refs/remotes/upstream/main
git diff --stat HEAD...refs/remotes/upstream/main
