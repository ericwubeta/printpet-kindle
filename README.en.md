# PrintPet Kindle

[简体中文](README.md) · [Installation guide](docs/INSTALL.en.md) · [Changelog](CHANGELOG.en.md)

See Bambu Lab print progress and AMS status on an e-ink Kindle. Version 0.7.0-rc1 adds an **800×600 landscape layout** for Spirit mode and in-app orientation switching (**Portrait / Landscape left-charging / Landscape right-charging**) so older Kindles can stay plugged in sideways on a desk stand, while keeping up to eight printers per account, four per overview page.

**A jailbreak and a working library launcher are required before installing PrintPet.** Testing used the 2016 eighth-generation Kindle KT3 on firmware 5.16.2.1.1. Core provides a plain dashboard. Spirit supports custom characters and includes a silent Big Fish sample. Date and weather do not require a Bambu account.

[Website downloads](https://printpet.684159.xyz/en/kindle#install) · [GitHub Releases](https://github.com/ericwubeta/printpet-kindle/releases)

## Build from source

Run `.\scripts\Build.ps1` in PowerShell on Windows with Go 1.24 or later. Python 3 is used for source auditing and the filament color data tools.

## Verification and licensing

A local Spirit setup on one KT3 (firmware 5.16.2.1.1) verified 0.7.0-rc1 landscape rendering, orientation switching in Settings, touch navigation, live printer telemetry, and clean exit, in addition to prior overview and detail checks. Eight-printer routing, pagination, and orientation rotation/touch inverse mapping are covered by automated tests. The public package passed host and simulated installation tests; a fresh installation on another Kindle remains to be tested. [Validation](VALIDATION.md)

The program is licensed under AGPL-3.0-only. The complete install includes corresponding source. The artwork has separate provenance and permissions. [License](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
