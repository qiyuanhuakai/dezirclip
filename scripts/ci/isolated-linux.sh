#!/usr/bin/env bash
# The disposable runner needs user namespaces for the private compositor.
# Scope the change to this invocation and verify a real read-only bind.
set -euo pipefail
[[ $GITHUB_ACTIONS == true && $RUNNER_ENVIRONMENT == github-hosted && $RUNNER_OS == Linux &&
   $GITHUB_RUN_ATTEMPT =~ ^[1-9][0-9]*$ && $GITHUB_RUN_ID =~ ^[1-9][0-9]*$ && $GITHUB_SHA =~ ^[a-f0-9]{40}$ ]]
key=kernel.apparmor_restrict_unprivileged_userns
if [[ -f /proc/sys/kernel/apparmor_restrict_unprivileged_userns ]]; then
  before=$(sysctl -n "$key")
  [[ $before == 0 || $before == 1 ]]
  if [[ $before == 1 ]]; then
    trap 'sudo -n sysctl -qw "$key=$before"; [[ $(sysctl -n "$key") == "$before" ]]' EXIT
    sudo -n sysctl -qw "$key=0"
  fi
  [[ $(sysctl -n "$key") == 0 ]]
fi
proof=$(mktemp -d)
printf '%s\n' "$GITHUB_RUN_ID/$GITHUB_RUN_ATTEMPT/$GITHUB_JOB/$GITHUB_SHA" > "$proof/source"
touch "$proof/mount"
bwrap --die-with-parent --unshare-all --ro-bind / / --dev /dev --ro-bind "$proof" "$proof" \
  --ro-bind "$proof/source" "$proof/mount" /bin/bash -ec '
    : >/dev/null
    cmp "$1/source" "$1/mount"
    if (echo forbidden >> "$1/mount") 2>/dev/null; then exit 1; fi' _ "$proof"
if bwrap --die-with-parent --unshare-all --ro-bind / / --dev /dev --ro-bind "$proof" "$proof" \
    --ro-bind "$proof/source" "$proof/missing" /bin/true; then
  echo "Unexpected ability to create a mountpoint on the read-only input" >&2
  exit 1
fi
[[ ! -s "$proof/mount" && ! -e "$proof/missing" ]]
rm -- "$proof/source" "$proof/mount"
rmdir -- "$proof"
"$@"
