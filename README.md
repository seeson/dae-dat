# dae-dat

Build merged `geosite.dat` / `geoip.dat` files for honk (and dae) from:

- your `Custom_Direct.list`, `Custom_Proxy.list`, `Custom_Game.list`, `Custom_Unlock.list` in `seeson/Custom_OpenClash_Rules`;
- the latest `geosite.dat` / `geoip.dat` from `Loyalsoldier/v2ray-rules-dat`.

The four custom categories are appended to the upstream dats as extra codes:

| Code | Source | Contents |
| --- | --- | --- |
| `CUSTOM-DIRECT` | `Custom_Direct.list` | domains + IPs |
| `CUSTOM-PROXY` | `Custom_Proxy.list` | domains + IPs |
| `CUSTOM-GAME` | `Custom_Game.list` | domains only (no IPs) |
| `CUSTOM-UNLOCK` | `Custom_Unlock.list` | domains + IPs |

The workflow runs daily at 22:00 UTC (06:00 Beijing) and on manual dispatch. It builds the merged dats, validates them with `dae validate`, and force-pushes a `release` branch containing:

```text
geosite.dat
geoip.dat
manifest.json
sha256sums.txt
geosite.dat.sha256sum
geoip.dat.sha256sum
LICENSE-dat
THIRD_PARTY_NOTICES.md
```

## honk configuration

honk has no `ext:"file.dat:tag"` support; it loads one `geosite.dat` and one `geoip.dat` and references categories by code. This repo is designed for that model.

```dae
assets {
    geodata {
        geosite: 'https://raw.githubusercontent.com/seeson/dae-dat/release/geosite.dat'
        geoip: 'https://raw.githubusercontent.com/seeson/dae-dat/release/geoip.dat'
        auto_update: true
        checksum: true
    }
}

routing {
    domain(geosite:CUSTOM-DIRECT) -> direct
    dip(geoip:CUSTOM-DIRECT) -> direct

    domain(geosite:CUSTOM-PROXY) -> proxy
    dip(geoip:CUSTOM-PROXY) -> proxy

    domain(geosite:CUSTOM-GAME) -> proxy
    domain(geosite:CUSTOM-UNLOCK) -> proxy
    dip(geoip:CUSTOM-UNLOCK) -> proxy

    fallback: proxy
}
```

Replace `proxy` with your own group name. Put the custom rules before broad `geosite:`/`geoip:` rules if you want your explicit custom lists to win. `CUSTOM-GAME` has no IPs, so no `dip(geoip:CUSTOM-GAME)` rule is generated or needed.

The new repo should be public if honk is going to auto-update these files; honk's geodata URL mechanism is not a private-repo authenticated URL. If the repo must stay private, host the two dats on a public static location or update them manually.

## Extra rule sets

The workflow also fetches the Clash rule providers listed in `rules/extra-rules.json`, converts MRS files with mihomo, normalizes YAML/text lists, and merges them as extra codes:

| Code | Sources | Used for |
|---|---|---|
| `EXTRA-ADBLOCK` | 666OS Tracking/Advertising, DustinWin `ads`, Advertising IP | ad blocking |
| `EXTRA-HDDOLBY` | `hddolby_Classical.yaml` | Hddolby direct |
| `EXTRA-LOCATIONDKS` | 666OS `LocationDKS.mrs` | 抖快书定位 |
| `EXTRA-XPTV` | 666OS `XPTV.mrs` + `XPTV.mrs` IP | XPTV direct |
| `EXTRA-STEAMCDN` | `Steam_CDN_Classical.yaml` | Steam CDN direct |
| `EXTRA-PRIVATETRACKER` | blackmatrix7 PrivateTracker | PT direct |
| `EXTRA-WECHAT` | blackmatrix7 WeChat | WeChat direct |

`EXTRA-WECHAT` keeps its domain entries; its single `IP-ASN,132203` entry is skipped because the V2Ray dat format has no ASN category. If that one IP range matters, add it as a normal IP-CIDR list or extend the merge tool.

The extra lists are combined by code and appended to the upstream dats; they are not independent dat files. See `THIRD_PARTY_NOTICES.md` for source licenses.

## License

The build scripts, workflow, and original source files in this repository are licensed under the MIT + No Capture License (MITNC-1.1); see `LICENSE`.

The generated `geosite.dat` and `geoip.dat`, and the `release` artifacts, include data derived from Loyalsoldier/v2ray-rules-dat (GPL-3.0) and other upstream sources. Those data files remain under their respective licenses and are not relicensed under MITNC-1.1. See `THIRD_PARTY_NOTICES.md`. The `release` bundle includes the upstream GPL-3.0 text as `LICENSE-dat`.

MITNC-1.1 is a source-available license, not OSI-approved open source; it includes a "No Capture" exclusion. Read the full text before relying on it.

## Local build

Requires Go 1.26+.

```bash
# upstream dats: download or copy Loyalsoldier release assets
mkdir -p upstream-dat
curl -fL -o upstream-dat/geosite.dat \
  https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat
curl -fL -o upstream-dat/geoip.dat \
  https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat

cd merge
go run . \
  -geosite-in ../upstream-dat/geosite.dat \
  -geoip-in ../upstream-dat/geoip.dat \
  -lists-dir ../Custom_OpenClash_Rules/rule \
  -out-dir ../out \
  -source-repo seeson/Custom_OpenClash_Rules \
  -source-sha "$(git -C ../Custom_OpenClash_Rules rev-parse HEAD)"

cd ..
DAE_LOCATION_ASSET="$PWD/out" dae validate -c merged-validate.dae
```

Run this from the repository root, and adjust the paths to your local checkout.

## Notes and limits

- Ports are not stored in domain/IP dat files. `Custom_Direct.list` currently has `SRC-PORT,41641` and `DST-PORT,7844`; they are listed in `manifest.json` under `excluded_ports` and must be handled with `sport()`/`dport()` rules if needed. `Custom_Port.list` is not part of this build.
- The merge tool appends all entries from the custom lists; it does not run the DLC redundant-domain remover. Counts in `manifest.json` are the source counts.
- Custom categories are appended as new codes; the tool fails if a code already exists in the upstream dat.
- Put custom rules before broad upstream rules in honk/dae routing if both can match.
- The merged dats include Loyalsoldier data and your lists. Check the upstream and original project licenses/notices before redistributing, especially if this public repo hosts the release branch.