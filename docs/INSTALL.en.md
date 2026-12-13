# Kindle installation guide

[简体中文](快速开始.md) · [Website guide](https://printpet.684159.xyz/en/kindle#install)

## Before installation, check that your Kindle is already jailbroken

PrintPet requires a jailbroken Kindle that can launch third-party programs from its library. Once the launcher works, install PrintPet over USB. PrintPet was tested on the 2016 eighth-generation Kindle KT3 with firmware 5.16.2.1.1. Check your model and current firmware in Device Info under Settings. [Amazon's Kindle identification guide](https://digprjsurvey.amazon.com/csad/help/node/Tnx3eeuXDtZL0Q91ms) · [Eighth-generation Kindle manual](https://d1ergij2b6wmg5.cloudfront.net/kug/kindle_8th/v1/en-US/html/kug.html)

For a community lookup, open [FTVDB’s Kindle firmware catalog](https://ftvdb.com/kindle/firmware/com.lab126.eink.eanab.os/). It lists KT3 as **Kindle Basic 2 (2016)** and includes firmware **5.16.2.1.1**. After matching the model and firmware, check the library launcher.

- **Already jailbroken.** If you have a third-party program in the library, such as a Scriptlet entry, try opening it. Continue to the download when the jailbreak and library launcher are ready.
- **Still using the factory setup, or unsure.** Note your model, current firmware, and whether any existing third-party program opens from the library. Use those details to check whether your Kindle meets the PrintPet installation prerequisites. Return once the jailbreak and library launcher are ready. [PrintPet installation support](https://github.com/ericwubeta/printpet-kindle/issues)

You will need a Windows computer, PowerShell 7.1 or later, and a USB data cable.

## Download and back up

Download the full 0.7.0-rc1 installation ZIP and `SHA256SUMS.txt`. Use `Get-FileHash .\printpet-kindle-0.7.0-rc1.zip -Algorithm SHA256` and compare the checksum before extracting. Exit PrintPet on the Kindle, if it is running. Connect the Kindle and open PowerShell in the extracted folder.

```powershell
.\scripts\Manage-Kindle.ps1 -Action Discover
.\scripts\Manage-Kindle.ps1 -Action Enroll -Model KT3 -Firmware 5.16.2.1.1 -Execute
.\scripts\Manage-Kindle.ps1 -Action Backup -Execute
```

Confirm the model and firmware on the Kindle before enrolling it. If it is already enrolled in the same working folder, skip Enroll. The verified backup of visible files is stored in `.local/session` on the computer.

## First installation

Choose Core for a plain dashboard or Spirit for a character dashboard with the Big Fish sample. Run one command to preview the changes. Add `-Execute` to the same command to write the app.

```powershell
.\scripts\Manage-Kindle.ps1 -Action Install -Mode Core -VerifiedJailbreak -ConfigPath .\examples\config.ams.example.json

.\scripts\Manage-Kindle.ps1 -Action Install -Mode Spirit -VerifiedJailbreak -AssetPackPath .\.local\demo-pack -ConfigPath .\examples\config.ams.example.json
```

For date and weather only, omit `-ConfigPath .\examples\config.ams.example.json`. The `-VerifiedJailbreak` switch confirms that your Kindle is already jailbroken and the library launcher works.

To use **Spirit landscape mode** (handy for keeping an older Kindle plugged in sideways on a stand), pass `-FontPath` with any standard Chinese `.ttf` font (for example an open-source Noto Sans SC `.ttf` or a local font such as `-FontPath C:\Windows\Fonts\Deng.ttf`) to install `kt3-standalone/font.ttf`. Without it, portrait mode continues working and landscape safely falls back to portrait. Once launched in Spirit mode, open **Settings → 屏幕方向** to switch between Portrait, Landscape (left charging), and Landscape (right charging).

## Update a public installation

Use the new package and follow the discovery, enrollment, and backup steps. Preview with `.\scripts\Manage-Kindle.ps1 -Action Install -VerifiedJailbreak`, then add `-Execute`. The installation keeps the existing mode, city settings, character preferences, and Bambu sign-in. To add monitoring to an existing weather-only install, back up `kt3-standalone/config.json` on Kindle and set `printer_enabled` to `true`.

## Sign in and view printers

1. Check that your printers are bound to your account in Bambu Handy.
2. On a first sign-in or when credentials expire, run `.\printpet-kindle-connect.ps1 -Language en`. Enter the verification code locally and select the default printer by its ID ending. An existing valid sign-in can continue to be used.
3. Safely eject and unplug the Kindle. Run **KT3_Environment_Check** from the library if you need to check its setup. Open **KT3_Standalone** for Core or **KT3_PrintPet** for Spirit.
4. Tap the **Devices (设备)** button. The overview shows four printers per page. Tap a card for details and use **Back (返回)** to return to the same page. Use **Refresh (刷新)** to update the list. The default printer stays first. If the account has more than eight printers, the other slots are filled by device name in order.
5. Wait for live printer status, then exit to the library and check normal reading.

For rollback, use the install record printed by the installer. Run `.\scripts\Manage-Kindle.ps1 -Action Rollback -ChangePath '<record path>'` first to preview and add `-Execute` once verified. Keep the same state directory used for installation.
