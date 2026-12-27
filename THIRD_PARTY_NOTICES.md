# Third-party notices

The build scripts, workflow, and original source files in this repository are licensed under the MIT + No Capture License (MITNC-1.1); see `LICENSE`.

The generated `geosite.dat` and `geoip.dat`, and anything published under the `release` branch, include data derived from upstream projects, including:

- `Loyalsoldier/v2ray-rules-dat` — GNU General Public License v3.0. The upstream repository's `LICENSE` applies to its data/files. The `release` bundle includes that text as `LICENSE-dat`.
- `v2fly/domain-list-community`, `v2fly/geoip`, and the other upstream projects/data sources referenced by the build. Their respective licenses and terms apply.
- Extra Clash rule providers fetched by `tools/fetch_extra.py` from `rules/extra-rules.json`:
  - `666OS/rules` — GPL-3.0 (Tracking/Advertising/LocationDKS/XPTV/Advertising IP).
  - `DustinWin/ruleset_geodata` — GPL-3.0 (`ads.mrs`).
  - `blackmatrix7/ios_rule_script` — GPL-2.0 (PrivateTracker/WeChat).
  - `seeson/Custom_OpenClash_Rules` — Hddolby/Steam_CDN classical lists; check the repository's license file/metadata (it has used CC-BY-SA-4.0/ArtifactShelix terms at different times).
- MaxMind GeoLite2 data, where used, is subject to MaxMind's GeoLite2 terms/EULA; see the upstream project notes.

MITNC-1.1 does not relicense third-party material. If you redistribute the generated dats or the `release` bundle, comply with GPL-3.0 and any other applicable terms, and retain the upstream notices.