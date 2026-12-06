#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 EricWU and contributors
# Parent-liveness safety guard; no timer in continuous display mode.
PARENT=$1
TICKS=$2
ORIGINAL=$3
RUN=$4
restore() {
    trap - 0 1 2 15
    lipc-set-prop com.lab126.powerd preventScreenSaver "$ORIGINAL"
    echo "GUARD_POWER_RESTORE_EXIT=$? original=$ORIGINAL"
    echo "GUARD_POWER_READBACK=$(lipc-get-prop com.lab126.powerd preventScreenSaver 2>/dev/null)"
    TPID=$(awk '{print $1}' "$RUN/touch-pid" 2>/dev/null)
    TTICKS=$(awk '{print $2}' "$RUN/touch-pid" 2>/dev/null)
    case "$TPID" in ''|*[!0-9]*) ;; *)
        # Only stop our native reader, never an unrelated reused PID.
        if [ -f "/proc/$TPID/stat" ] && [ "$(cat "/proc/$TPID/comm" 2>/dev/null)" = kt3-standalone ] && [ "$(awk '{print $22}' /proc/$TPID/stat)" = "$TTICKS" ]; then
            PPID_SEEN=$(awk '{print $4}' "/proc/$TPID/stat")
            [ "$PPID_SEEN" = "$PARENT" ] || [ "$PPID_SEEN" = 1 ] && kill "$TPID" 2>/dev/null
        fi ;; esac
    WPID=$(awk '{print $1}' "$RUN/worker-pid" 2>/dev/null)
    WTICKS=$(awk '{print $2}' "$RUN/worker-pid" 2>/dev/null)
    case "$WPID" in ''|*[!0-9]*) ;; *)
        if [ -f "/proc/$WPID/stat" ] && [ "$(cat "/proc/$WPID/comm" 2>/dev/null)" = kt3-standalone ] && [ "$(awk '{print $22}' /proc/$WPID/stat)" = "$WTICKS" ]; then
            WPPID=$(awk '{print $4}' /proc/$WPID/stat)
            if [ "$WPPID" = "$PARENT" ] || [ "$WPPID" = 1 ]; then kill "$WPID" 2>/dev/null; fi
        fi ;; esac

}
trap restore 0
trap 'exit 0' 1 2 15
while :; do
    CURRENT=$(awk '{print $22}' "/proc/$PARENT/stat" 2>/dev/null)
    [ "$CURRENT" = "$TICKS" ] || { echo GUARD_PARENT_GONE; exit 0; }
    sleep 2
done
