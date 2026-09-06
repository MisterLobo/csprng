# License Check Skill

## Purpose

Verify OSS licenses before adopting any new tool, infra, or runtime. Source of truth: docs/architecture/license-policy.md

## Workflow

1. Identify the tool/library to adopt
2. Find its license (primary source: LICENSE file, repo, package registry)
3. Check against license-policy.md tiers:
   - GREEN (MIT, Apache-2.0, BSD, ISC, PSF) — cleared
   - YELLOW (MPL-2.0) — cleared with note
   - ORANGE (AGPL) — waiver + unmodified-use-only
   - RED (BSL, SSPL, RSAL, proprietary) — rejected, needs waiver

## Commands

### Check npm package license

npm view <package> license

### Check Go module license

go list -m -json <module> | jq .License

### Check PyPI package license

pip show <package> | grep License

### Check Cargo crate license

cargo metadata --format-version 1 | jq '.packages[].license'

### Check GitHub repo license

curl -s https://api.github.com/repos/<owner>/<repo> | jq .license.spdx_id

## Tier summary

| Tier   | License                        | Rule                              |
| ------ | ------------------------------ | --------------------------------- |
| GREEN  | MIT, Apache-2.0, BSD, ISC, PSF | Use freely                        |
| YELLOW | MPL-2.0                        | Share back modified covered files |
| ORANGE | AGPL (any)                     | Waiver + unmodified-use-only      |
| RED    | BSL, SSPL, RSAL, proprietary   | Rejected, needs waiver            |

## Important notes

- Check the actual LICENSE file, not just package registry (can be outdated)
- AGPL requires modification to trigger — running unmodified is usually fine
- Waivers need user/legal approval before adopting ORANGE/RED
- Record all findings in license-policy.md changelog
