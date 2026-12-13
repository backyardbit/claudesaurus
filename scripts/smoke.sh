#!/bin/bash
set -euo pipefail
out=${1:-smoke}
mkdir -p "$out"
claudesaurus --check 2>&1 | tee "$out/chat.log"
if [[ $(uname -s) == Darwin ]]; then
  claudesaurus pr backyardbit/claudesaurus#1 --check 2>&1 | tee "$out/pr.log"
  claudesaurus projects --check 2>&1 | tee "$out/projects.log"
fi
