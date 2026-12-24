#!/bin/sh
# Runs a program alone in a cgroup of its own, with the memory, CPU and
# process controllers, which is what the container engine needs to enforce
# limits. For the tests: go test -exec scripts/with-cgroup.sh (make limits).
set -e
if systemd-run --user --scope --quiet -p Delegate=yes true 2>/dev/null; then
	exec systemd-run --user --scope --quiet -p Delegate=yes "$@"
fi
# No systemd for this user (a CI runner): made by hand, which takes root.
group=/sys/fs/cgroup/capivaraflow-test-$$
sudo -n sh -c "mkdir $group && echo '+cpu +memory +pids' > /sys/fs/cgroup/cgroup.subtree_control && chown -R $(id -u) $group && echo $$ > $group/cgroup.procs"
exec "$@"
