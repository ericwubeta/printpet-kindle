# Kindle installation guide

[简体中文](快速开始.md) · [Website guide](https://printpet.684159.xyz/en/kindle#install)

Use the 2016 eighth-generation Kindle KT3 on firmware 5.16.2.1.1 with an existing compatible KPM or Scriptlet library launcher. You will need a Windows computer, PowerShell 7.1 or later, and a USB data cable.

## Download and back up

Download the full 0.6.0-rc1 installation ZIP and @TICK@SHA256SUMS.txt@TICK@. Use @TICK@Get-FileHash .\printpet-kindle-0.6.0-rc1.zip -Algorithm SHA256@TICK@ and compare the checksum before extracting. Exit PrintPet on the Kindle, if it is running. Connect the Kindle and open PowerShell in the extracted folder.

@TICK@@TICK@@TICK@powershell
.\scripts\Manage-Kindle.ps1 -Action Discover
.\scripts\Manage-Kindle.ps1 -Action Enroll -Model KT3 -Firmware 5.16.2.1.1 -Execute
.\scripts\Manage-Kindle.ps1 -Action Backup -Execute
@TICK@@TICK@@TICK@

Confirm the model and firmware on the Kindle before enrolling it. If it is already enrolled in the same working folder, skip Enroll. The verified backup of visible files is stored in @TICK@.local/session@TICK@ on the computer.

## First installation

Choose Core for a plain dashboard or Spirit for a character dashboard with the Big Fish sample. Run one command to preview the changes. Add @TICK@-Execute@TICK@ to the same command to write the app.

@TICK@@TICK@@TICK@powershell
.\scripts\Manage-Kindle.ps1 -Action Install -Mode Core -VerifiedJailbreak -ConfigPath .\examples\config.ams.example.json

.\scripts\Manage-Kindle.ps1 -Action Install -Mode Spirit -VerifiedJailbreak -AssetPackPath .\.local\demo-pack -ConfigPath .\examples\config.ams.example.json
@TICK@@TICK@@TICK@

For date and weather only, omit @TICK@-ConfigPath .\examples\config.ams.example.json@TICK@. The @TICK@-VerifiedJailbreak@TICK@ switch confirms your Kindle already has a compatible environment for running PrintPet.

## Update a public installation

Use the new package and follow the discovery, enrollment, and backup steps. Preview with @TICK@.\scripts\Manage-Kindle.ps1 -Action Install -VerifiedJailbreak@TICK@, then add @TICK@-Execute@TICK@. The installation keeps the existing mode, city settings, character preferences, and Bambu sign-in. To add monitoring to an existing weather-only install, back up @TICK@kt3-standalone/config.json@TICK@ on Kindle and set @TICK@printer_enabled@TICK@ to @TICK@true@TICK@.

## Sign in and view printers

1. Check that your printers are bound to your account in Bambu Handy.
2. On a first sign-in or when credentials expire, run @TICK@.\printpet-kindle-connect.ps1 -Language en@TICK@. Enter the verification code locally and select the default printer by its ID ending. An existing valid sign-in can continue to be used.
3. Safely eject and unplug the Kindle. Run **KT3_Environment_Check** from the library if you need to check its setup. Open **KT3_Standalone** for Core or **KT3_PrintPet** for Spirit.
4. Tap the **Devices (设备)** button. The overview shows four printers per page. Tap a card for details and use **Back (返回)** to return to the same page. Use **Refresh (刷新)** to update the list. The default printer stays first. If the account has more than eight printers, the other slots are filled by device name in order.
5. Wait for live printer status, then exit to the library and check normal reading.

For rollback, use the install record printed by the installer. Run @TICK@.\scripts\Manage-Kindle.ps1 -Action Rollback -ChangePath '<record path>'@TICK@ first to preview and add @TICK@-Execute@TICK@ once verified. Keep the same state directory used for installation.
