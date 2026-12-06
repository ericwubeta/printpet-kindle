#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Read-only capability report. Run on Kindle, never on Windows/WSL.
BASE=/mnt/us/kt3-standalone
mkdir -p "$BASE" || exit 1
exec > "$BASE/environment.txt" 2>&1
echo 'KT3_ENVIRONMENT_CHECK 0.5.0-rc1'
date
uname -sm
echo '== firmware =='
cat /etc/version.txt 2>/dev/null
echo '== commands (no repair) =='
for file in /var/local/kmc/bin/su /var/local/kmc/bin/fbink /var/local/kmc/bin/input_scan; do
    if [ -x "$file" ]; then echo "OK $file"; else echo "MISSING $file"; fi
done
for command in lipc-get-prop lipc-set-prop awk sed stat; do
    command -v "$command" || echo "MISSING $command"
done
FONT=/var/local/font/mnt/zh-Hans_font/fonts/STYuanMedium.ttf
if [ -r "$FONT" ]; then echo 'FONT_READABLE=1'; else echo 'FONT_READABLE=0'; fi
echo '== touchscreen (no grab) =='
/var/local/kmc/bin/input_scan -m touchscreen -p -q
echo '== power readback (no set) =='
lipc-get-prop com.lab126.powerd preventScreenSaver
echo '== root capability via existing KPM su (read-only id) =='
if [ "$(id -u)" = 0 ]; then id; else /var/local/kmc/bin/su -c id; fi
echo 'CHECK_FINISHED (inspect each result; not jailbreak or OTA proof)'
