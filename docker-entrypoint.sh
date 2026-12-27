#!/bin/sh

set -eu

CONFIG="${CONFIG:-/config}"
DATA="${DATA:-/assets}"

fail() {
    log "user $uid:$gid cannot write to $1"
    log "make sure the volume is not read-only, or set PUID and PGID to its owner"
    exit 1
}

log() {
    echo "podgrab: $*" >&2
}

run_as=""
if [ "$(id -u)" = 0 ]; then
    mkdir -p "$CONFIG" "$DATA"

    # Default to whoever already owns the data folders, else 1000:1000.
    owner=1000 group=1000
    if [ -n "$(awk '$1 == 0 && $2 != 0 && $3 == 1' /proc/self/uid_map 2>/dev/null)" ]; then
        owner=0 group=0
    fi
    for dir in "$DATA" "$CONFIG"; do
        if [ "$(stat -c %u "$dir")" != 0 ]; then
            owner=$(stat -c %u "$dir") group=$(stat -c %g "$dir")
        fi
    done
    uid="${PUID:-$owner}"
    gid="${PGID:-$group}"

    if [ "$uid" = 0 ]; then
        : # no-op if root
    elif [ -n "${PUID:-}${PGID:-}" ]; then
        find "$CONFIG" "$DATA" \( ! -user "$uid" -o ! -group "$gid" \) \
            -exec chown -h "$uid:$gid" {} + || log "warning: could not change the owner of some files"
    else
        find "$CONFIG" "$DATA" -user 0 \
            -exec chown -h "$uid:$gid" {} + || log "warning: could not change the owner of some files"
    fi
    run_as="su-exec $uid:$gid"
else
    uid=$(id -u) gid=$(id -g)
fi

for dir in "$CONFIG" "$DATA"; do
    $run_as sh -c 'f=$(mktemp "$1/.write-test.XXXXXX") && rm "$f"' sh "$dir" 2>/dev/null || fail "$dir"
done
db="$CONFIG/podgrab.db"
if [ -e "$db" ] && ! $run_as test -w "$db"; then
    fail "$db"
fi

log "running as $uid:$gid"
exec $run_as "$@"
