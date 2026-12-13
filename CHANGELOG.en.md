# Changelog

## 0.7.0-rc1 · December 13, 2026

- Add a full **800×600 landscape layout** for Spirit mode across Home (character and status on the left, progress bar and two AMS rows on the right), Details, 2×2 Device Overview, 3×2 Role Picker, and two-column Settings—designed for keeping older Kindles plugged in sideways on a desk stand.
- Add **Screen Orientation** in Settings to cycle freely between **Portrait**, **Landscape (left charging)**, and **Landscape (right charging)**, persisted in `preferences.json` while remaining backward-compatible with older preference files.
- Render full frames in pure Go and rotate 90°/270° in memory into a single 600×800 `fbink -g` PNG update with exact inverse touch coordinate mapping—never altering Kindle system rotation state so exiting always returns cleanly to the portrait library.
- Support a user-supplied standard TTF/TTC Chinese font at `kt3-standalone/font.ttf` (with an optional `-FontPath` parameter in `Manage-Kindle.ps1`) for landscape text rendering; safely falls back to portrait without crashing if absent.
- Verified on a real KT3 (5.16.2.1.1) local Spirit installation for landscape display, orientation switching, touch controls, and exit. The public package passed host and simulated installation checks; a fresh install of the public package on another Kindle remains to be verified.

## 0.6.0-rc1 · December 6, 2026

- Monitor up to eight printers on one Bambu account, four per overview page, with each printer's live state, progress, and time remaining.
- Tap a printer for its job, temperatures, alerts, and AMS. Back returns to the same overview page. The configured printer stays first.
- Use one TLS MQTT session while routing each report to its own printer. A rejected subscription for one printer leaves the others active.
- Bundle the Windows Bambu sign-in helper and publish Chinese and English guides for fresh installs, updates, and changing printers.
- An internal build on one KT3 verified the overview, first-printer detail, back navigation, a live primary printer, and a clean exit. Eight-printer telemetry and navigation were simulated. A fresh install of the public package on a Kindle remains unverified.

[Earlier notes in Chinese](CHANGELOG.md)
