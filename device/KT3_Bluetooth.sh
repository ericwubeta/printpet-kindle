#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 EricWU and contributors
# Return when the native pairing dialog closes, not after a fixed blank wait.
if [ "$(id -u)" != 0 ]; then
    exec /var/local/kmc/bin/su -c 'sh /mnt/us/documents/KT3_Bluetooth.sh'
fi
BASE=/mnt/us/kt3-standalone
mkdir -p "$BASE"
exec >> "$BASE/bluetooth-pairing-v3.log" 2>&1
echo 'BLUETOOTH_PAIRING_START candidate=3 lifecycle=system_dialog'
date
LOCK_PID=$(cat /tmp/kt3-dashboard.lock/pid 2>/dev/null)
case "$LOCK_PID" in ''|*[!0-9]*) ;; *)
    if kill -0 "$LOCK_PID" 2>/dev/null; then
        echo 'PAIRING_BLOCKED information_screen_running=1'
        /var/local/kmc/bin/fbink -q -t 'regular=/var/local/font/mnt/zh-Hans_font/fonts/STYuanMedium.ttf,px=24,left=24,top=110' '请先退出信息屏，再打开蓝牙配对。' || :
        sleep 4
        exit 14
    fi
;; esac
SET=/usr/bin/lipc-set-prop
[ -x "$SET" ] || SET=$(command -v lipc-set-prop)
[ -n "$SET" ] || exit 20
"$SET" -s com.lab126.btfd BTenable '1:1'
ENABLE_EXIT=$?
[ "$ENABLE_EXIT" = 0 ] || exit "$ENABLE_EXIT"
"$SET" -s com.lab126.pillow customDialog '{"name":"bt_wizard_dialog","clientParams":{"show":true,"winmgrModal":true,"replySrc":""}}'
DIALOG_EXIT=$?
[ "$DIALOG_EXIT" = 0 ] || exit "$DIALOG_EXIT"
SEEN=0
CLOSED=0
COUNT=0
REASON=dialog_not_seen
if command -v xwininfo >/dev/null 2>&1; then
    while [ "$COUNT" -lt 180 ]; do
        if xwininfo -display :0.0 -root -tree 2>/dev/null | grep 'bt-wizard-dialog' | grep 'IsViewable' >/dev/null; then
            if [ "$SEEN" = 0 ]; then echo 'PAIRING_DIALOG_VISIBLE=1'; fi
            SEEN=1
            CLOSED=0
        else
            if [ "$SEEN" = 1 ]; then
                CLOSED=$((CLOSED+1))
                if [ "$CLOSED" -ge 2 ]; then REASON=dialog_closed; break; fi
            elif [ "$COUNT" -ge 20 ]; then break
            fi
        fi
        sleep 1
        COUNT=$((COUNT+1))
    done
    [ "$COUNT" -lt 180 ] || REASON=dialog_wait_timeout
else
    REASON=window_probe_unavailable
    sleep 15
fi
printf '{"candidate":3,"enable_exit":%s,"dialog_request_exit":%s,"window_seen":%s,"reason":"%s","voiceview_enabled_by_helper":false}\n' "$ENABLE_EXIT" "$DIALOG_EXIT" "$SEEN" "$REASON" > "$BASE/bluetooth-pairing-v3-result.json"
echo "BLUETOOTH_PAIRING_END candidate=3 reason=$REASON"
exit 0
