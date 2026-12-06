#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 EricWU and contributors
# Core or optional character screen. No boot hooks or stopped services.
BASE=/mnt/us/kt3-standalone
if [ "$(id -u)" != 0 ]; then
    exec /var/local/kmc/bin/su -c 'sh /mnt/us/documents/KT3_Standalone.sh'
fi
umask 022
mkdir -p "$BASE"
[ -f "$BASE/dashboard.log" ] && [ "$(wc -c < "$BASE/dashboard.log")" -gt 262144 ] && mv "$BASE/dashboard.log" "$BASE/dashboard.previous.log"
exec >> "$BASE/dashboard.log" 2>&1
FBINK=/var/local/kmc/bin/fbink
SCAN=/var/local/kmc/bin/input_scan
NATIVE="$BASE/kt3-standalone"
BUILD=0.6.0-rc1
MODE=core
if [ -f "$BASE/mode.txt" ]; then
    REQUESTED_MODE=$(tr -d '\r\n' < "$BASE/mode.txt")
    case "$REQUESTED_MODE" in core|spirit) MODE=$REQUESTED_MODE ;; esac
fi
RUNTIME=/tmp/kt3-standalone-$$
LOCK=/tmp/kt3-dashboard.lock
REASON=preflight
GUARD_PID=
TOUCH_PID=
OWN_LOCK=0
POWER_CHANGED=0
OLD_POWER=
SESSION=
START=$(cut -d. -f1 /proc/uptime)
SESSION=$$-$START
WORKER_PID=
event() { :; }
cleanup() {
    CODE=$?
    trap - 0 1 2 15
    echo "EXIT reason=$REASON code=$CODE"
    if [ -n "$WORKER_PID" ]; then kill "$WORKER_PID" 2>/dev/null; wait "$WORKER_PID" 2>/dev/null; fi
    if [ "$POWER_CHANGED" = 1 ]; then
        lipc-set-prop com.lab126.powerd preventScreenSaver "$OLD_POWER"
        RESTORED=$?
        echo "POWER_RESTORE_EXIT=$RESTORED original=$OLD_POWER"
    fi
    if [ -n "$TOUCH_PID" ]; then kill "$TOUCH_PID" 2>/dev/null; wait "$TOUCH_PID" 2>/dev/null; fi
    if [ -n "$GUARD_PID" ]; then kill "$GUARD_PID" 2>/dev/null; wait "$GUARD_PID" 2>/dev/null; fi
    if [ -n "$OLD_POWER" ]; then
        POWER_AFTER=$(lipc-get-prop com.lab126.powerd preventScreenSaver 2>/dev/null)
        if [ "$POWER_AFTER" = "$OLD_POWER" ]; then POWER_MATCH=1; else POWER_MATCH=0; RESTORED=40; fi
        echo "POWER_AFTER_RESTORE=$POWER_AFTER matches_original=$POWER_MATCH"
    else
        POWER_AFTER=not_checked
        POWER_MATCH=not_checked
    fi
    [ ! -s "$RUNTIME/touch-event" ] || { cp "$RUNTIME/touch-event" "$BASE/last-touch.json"; cat "$RUNTIME/touch-event"; }
    if [ -n "$WORKER_PID" ] && [ -s "$BASE/screen-status.json" ]; then RENDERS=$(sed -n 's/.*"renders":\([0-9][0-9]*\).*/\1/p' "$BASE/screen-status.json"); fi
    printf '{"device_build":"%s","session":"%s","reason":"%s","exit_code":%s,"renders":%s,"limit_seconds":%s,"power_before":"%s","power_after":"%s","power_match":"%s","power_restore":"%s"}\n' \
        "$BUILD" "$SESSION" "$REASON" "$CODE" "${RENDERS:-0}" "${LIMIT:-0}" "$OLD_POWER" "$POWER_AFTER" "$POWER_MATCH" "$RESTORED" > "$BASE/last-run.json"
    event exit "$CODE"
    rm -f "$RUNTIME/touch-event" "$RUNTIME/touch-event.tmp" "$RUNTIME/touch-ready" "$RUNTIME/touch-info.json" "$RUNTIME/ui-exit" "$RUNTIME/control" "$RUNTIME/frame.next.png" "$RUNTIME/frame.png" "$RUNTIME/touch-pid" "$RUNTIME/worker-pid" "$RUNTIME/exit"
    rmdir "$RUNTIME" 2>/dev/null
    if [ "$OWN_LOCK" = 1 ]; then rm -f "$LOCK/pid"; rmdir "$LOCK"; fi
    date
    # Official launcher normal appmgr exit restores the Kindle UI.
}
trap cleanup 0
trap 'REASON=signal; exit 130' 1 2 15
echo "KT3_DASHBOARD_START version=$BUILD session=$SESSION mode=$MODE"
date
[ -x "$FBINK" ] || { echo FBINK_MISSING; exit 10; }
if ! mkdir "$LOCK" 2>/dev/null; then
    EXISTING=$(cat "$LOCK/pid" 2>/dev/null)
    case "$EXISTING" in ''|*[!0-9]*) ;; *) kill -0 "$EXISTING" 2>/dev/null && { echo ALREADY_RUNNING; exit 14; } ;; esac
    rm -f "$LOCK/pid"
    rmdir "$LOCK" 2>/dev/null
    mkdir "$LOCK" || exit 14
fi
OWN_LOCK=1
echo $$ > "$LOCK/pid"
mkdir "$RUNTIME" || exit 15
# No implicit deadline. Retired acceptance-seconds.txt is deliberately ignored.
LIMIT=0
LAST_VERSION=
FAILURES=0
RENDERS=0
TOUCH_AVAILABLE=0
RESTORED=not_changed
OFFLINE=0
FONT=/var/local/font/mnt/zh-Hans_font/fonts/STYuanMedium.ttf
[ -r "$FONT" ] || { REASON=font_missing; exit 22; }
offline() {
    if [ "$OFFLINE" = 0 ]; then
        echo "OFFLINE retaining_frame=1 uptime=$(cut -d. -f1 /proc/uptime)"
        if [ -r "$FONT" ]; then
            "$FBINK" -q -t "regular=$FONT,px=18,left=28,top=748" '网络中断：画面已暂停，轻触可退出' || :
        fi
        OFFLINE=1
    fi
    LAST_VERSION=
}
# Establish local exit before any network request, including an offline launch.
chmod +x "$NATIVE" 2>/dev/null
[ -x "$NATIVE" ] || { REASON=touch_reader_missing; exit 30; }
INTERACTIVE=0
if [ "$MODE" = spirit ] || [ "$("$NATIVE" screen --config "$BASE/config.json" --printer-mode)" = fleet ]; then
    INTERACTIVE=1
fi
if [ -x "$SCAN" ]; then
    TOUCH=$($SCAN -m touchscreen -p -q 2>/dev/null | tr ',' '\n' | sed -n '1p')
    case "$TOUCH" in /dev/input/event[0-9]*)
        if [ -c "$TOUCH" ]; then
            if [ "$INTERACTIVE" = 1 ] && ! "$NATIVE" touch-probe --device "$TOUCH" --out "$RUNTIME/touch-info.json"; then
                if [ "$MODE" = spirit ]; then REASON=touch_calibration_failed; exit 27; fi
                INTERACTIVE=0
                echo "FLEET_TOUCH_UNAVAILABLE using_legacy_core=1"
            fi
            if [ "$INTERACTIVE" = 1 ]; then
                TOUCH_AVAILABLE=1
            else
                "$NATIVE" touch --device "$TOUCH" --marker "$RUNTIME/touch-event" --ready "$RUNTIME/touch-ready" &
                TOUCH_PID=$!
                echo "$TOUCH_PID $(awk '{print $22}' /proc/$TOUCH_PID/stat)" > "$RUNTIME/touch-pid"
                for ready_try in 1 2 3; do
                    [ -s "$RUNTIME/touch-ready" ] && break
                    kill -0 "$TOUCH_PID" 2>/dev/null || break
                    sleep 1
                done
                [ ! -s "$RUNTIME/touch-ready" ] || TOUCH_AVAILABLE=1
            fi
        fi ;; esac
fi
echo "TOUCH_AVAILABLE=$TOUCH_AVAILABLE path=$TOUCH filter=press_only"
[ "$TOUCH_AVAILABLE" = 1 ] || { REASON=touch_unavailable; exit 27; }
OLD_POWER=$(lipc-get-prop com.lab126.powerd preventScreenSaver 2>/dev/null)
echo "POWER_ORIGINAL=$OLD_POWER"
case "$OLD_POWER" in 0|1) ;; *) REASON=power_property_unavailable; exit 26 ;; esac
PARENT_TICKS=$(awk '{print $22}' /proc/$$/stat)
sh "$BASE/guard.sh" "$$" "$PARENT_TICKS" "$OLD_POWER" "$RUNTIME" &
GUARD_PID=$!
if [ "$OLD_POWER" = 0 ]; then
    POWER_CHANGED=1
    lipc-set-prop com.lab126.powerd preventScreenSaver 1 || { REASON=power_set_failed; exit 28; }
fi
POWER_ACTIVE=$(lipc-get-prop com.lab126.powerd preventScreenSaver 2>/dev/null)
echo "POWER_DURING_DISPLAY=$POWER_ACTIVE limit_seconds=$LIMIT"
[ "$POWER_ACTIVE" = 1 ] || { REASON=power_readback_failed; exit 29; }
chmod +x "$BASE/kt3-standalone"
# Import the specifically staged account file to root-only storage, then remove the USB copy.
if [ -f "$BASE/bambu-import.json" ]; then
    mkdir -p /var/local/kt3-standalone || { REASON=credential_directory_failed; exit 32; }
    chmod 700 /var/local/kt3-standalone || { REASON=credential_directory_permission_failed; exit 32; }
    (umask 077; cp "$BASE/bambu-import.json" /var/local/kt3-standalone/bambu.json.next) || { REASON=credential_import_failed; exit 33; }
    chmod 600 /var/local/kt3-standalone/bambu.json.next || { REASON=credential_permission_failed; exit 33; }
    mv /var/local/kt3-standalone/bambu.json.next /var/local/kt3-standalone/bambu.json || { REASON=credential_commit_failed; exit 34; }
    CREDENTIAL_MODE=$(stat -c '%u:%a' /var/local/kt3-standalone/bambu.json)
    [ "$CREDENTIAL_MODE" = 0:600 ] || { REASON=credential_permission_check_failed; exit 36; }
    rm -f "$BASE/bambu-import.json"
    [ ! -f "$BASE/bambu-import.json" ] || { REASON=credential_usb_cleanup_failed; exit 35; }
    echo "BAMBU_CREDENTIAL_IMPORTED owner_mode=$CREDENTIAL_MODE usb_copy_removed=1"
fi
if [ -f "$BASE/screen-status.json" ]; then
    mv "$BASE/screen-status.json" "$BASE/screen-status.previous.json" || { REASON=status_archive_failed; exit 37; }
fi
if [ "$MODE" = spirit ]; then
    # Missing optional artwork is handled by the native basic-screen fallback.
    "$NATIVE" screen --config "$BASE/config.json" --base "$BASE" --spirits "$BASE/spirits" \
        --touch-device "$TOUCH" --touch-ready "$RUNTIME/touch-ready" --ui-exit "$RUNTIME/ui-exit" &
elif [ "$INTERACTIVE" = 1 ]; then
    "$NATIVE" screen --config "$BASE/config.json" --base "$BASE" \
        --touch-device "$TOUCH" --touch-ready "$RUNTIME/touch-ready" --ui-exit "$RUNTIME/ui-exit" &
else
    "$NATIVE" screen --config "$BASE/config.json" --base "$BASE" &
fi
WORKER_PID=$!
echo "$WORKER_PID $(awk '{print $22}' /proc/$WORKER_PID/stat)" > "$RUNTIME/worker-pid"
while :; do
    [ ! -s "$RUNTIME/touch-event" ] || { REASON=touch; exit 0; }
    [ ! -s "$RUNTIME/ui-exit" ] || { REASON=user_exit; exit 0; }
    if [ "$INTERACTIVE" = 0 ]; then
    kill -0 "$TOUCH_PID" 2>/dev/null || {
        [ ! -s "$RUNTIME/touch-event" ] || { REASON=touch; exit 0; }
        REASON=touch_reader_failed; exit 31
    }
    fi
    kill -0 "$WORKER_PID" 2>/dev/null || {
        wait "$WORKER_PID"; RESULT=$?
        if [ -s "$RUNTIME/ui-exit" ]; then REASON=user_exit; else REASON=renderer_stopped; fi
        exit "$RESULT"
    }
    sleep 1
done
