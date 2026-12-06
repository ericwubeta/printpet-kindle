# Changelog

## 0.6.0-rc1 · December 6, 2026

- Monitor up to eight printers on one Bambu account, four per overview page, with each printer's live state, progress, and time remaining.
- Tap a printer for its job, temperatures, alerts, and AMS. Back returns to the same overview page. The configured printer stays first.
- Use one TLS MQTT session while routing each report to its own printer. A rejected subscription for one printer leaves the others active.
- Bundle the Windows Bambu sign-in helper and publish Chinese and English guides for fresh installs, updates, and changing printers.
- An internal build on one KT3 verified the overview, first-printer detail, back navigation, a live primary printer, and a clean exit. Eight-printer telemetry and navigation were simulated. A fresh install of the public package on a Kindle remains unverified.

[Earlier notes in Chinese](CHANGELOG.md)
