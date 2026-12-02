#!/bin/sh
# Backs up or restores Stalwart's data volume as a tar file. Stalwart is stopped meanwhile, so
# RocksDB is consistent on disk, and started again afterwards. Runbook: docs/deploy.md.
# Usage: sh deploy/volume.sh backup|restore FILE [--context NAME]
set -eu
# shellcheck source=deploy/common.sh
. "$(dirname "$0")/common.sh"
[ $# -ge 2 ] || { printf 'usage: sh %s backup|restore FILE [--context NAME]\n' "$0" >&2; exit 2; }
action=$1
file=$2
shift 2
parse_args "$@"
case $action in
  backup) [ ! -e "$file" ] || die "$file exists; pick a new file" ;;
  restore) [ -s "$file" ] || die "$file is missing or empty" ;;
  *) die "unknown action $action; want backup or restore" ;;
esac

# The helper pod runs Stalwart's own image (it has tar) on the same volume, as root: only root may
# set the mount root's mode and time, and tar as root restores each file's owner from the archive.
image=$(k get deploy stalwart -o 'jsonpath={.spec.template.spec.containers[0].image}')
pod=stalwart-volume
overrides=$(jq -nc --arg img "$image" '{spec:{securityContext:{runAsUser:0},
  containers:[{name:"v",image:$img,command:["sleep","3600"],volumeMounts:[{name:"data",mountPath:"/data"}]}],
  volumes:[{name:"data",persistentVolumeClaim:{claimName:"stalwart-data"}}]}}')

# --now: sleep runs as PID 1 and ignores SIGTERM, so the default grace period only delays.
drop_pod() { k delete pod "$pod" --ignore-not-found --now >/dev/null; }
restart() {
  drop_pod
  k scale deploy/stalwart --replicas=1 >/dev/null
  wait_ready
  printf 'started: stalwart\n'
}
k scale deploy/stalwart --replicas=0 >/dev/null
trap restart EXIT
trap 'exit 130' INT TERM
k wait --for=delete pod -l app=stalwart --timeout=120s >/dev/null
printf 'stopped: stalwart\n'
drop_pod
k run "$pod" --restart=Never --image "$image" --overrides "$overrides" >/dev/null
k wait --for=condition=Ready "pod/$pod" --timeout=120s >/dev/null

if [ "$action" = backup ]; then
  # A failed copy must not leave a file that looks like a backup.
  k exec "$pod" -- tar -C /data -cf - . >"$file.partial" || { rm -f "$file.partial"; die "backup failed; $file not written"; }
  mv "$file.partial" "$file"
  printf 'backed up: %s (%s bytes)\n' "$file" "$(wc -c <"$file" | tr -d ' ')"
else
  k exec "$pod" -- find /data -mindepth 1 -delete
  k exec -i "$pod" -- tar -C /data -xf - <"$file"
  printf 'restored: %s\n' "$file"
fi
