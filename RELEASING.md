# Releasing Armarito

Armarito uses **Release Please** to manage Semantic Versioning, changelogs, Git tags, and GitHub Releases automatically from `main`—no manual tagging or version-bumping scripts required.

## How Stable Releases Work

1. Use clear Conventional Commit prefixes on pull request titles merged to `main`:
   - **Pre-`1.0` (`0.x.y`):**
     - `fix: ...` → bumps the patch version (`0.1.0` → `0.1.1`)
     - `feat: ...` or `feat!: ...` → bumps the minor version (`0.1.0` → `0.2.0`)
     - Include `Release-As: 1.0.0` in a commit footer when ready to promote to `1.0.0`
   - **`1.0.0` and later:**
     - `fix: ...` → bumps the patch version (`1.0.0` → `1.0.1`)
     - `feat: ...` → bumps the minor version (`1.0.0` → `1.1.0`)
     - `feat!: ...` (or `BREAKING CHANGE:` in the commit body) → bumps the major version (`1.0.0` → `2.0.0`)
2. Whenever new commits land on `main`, [.github/workflows/release.yml](.github/workflows/release.yml) automatically opens or updates a **Release PR** that:
   - Calculates the next SemVer version in `.release-please-manifest.json`
   - Updates [armarito/config.yaml](armarito/config.yaml), [internal/api/openapi.json](internal/api/openapi.json), and [armarito/CHANGELOG.md](armarito/CHANGELOG.md)
3. Review and merge the Release PR into `main`.
4. Merging the Release PR automatically creates the `vX.Y.Z` tag and GitHub Release, then triggers the rest of [.github/workflows/release.yml](.github/workflows/release.yml):
   - Runs Go formatting, Go race tests, JS 1D barcode decoder tests, `govulncheck`, and `gosec`
   - Builds natively on `ubuntu-latest` (`amd64`) and `ubuntu-24.04-arm` (`arm64`) with no emulation
   - Publishes multi-architecture container images:
     - `ghcr.io/damiapoquet/armarito` (`0.Y.Z`, `0.Y`, `latest` for `0.x`; `X.Y.Z`, `X.Y`, `X`, `latest` for `>=1.0.0`)
     - `ghcr.io/damiapoquet/armarito-ha` (`X.Y.Z`, `latest`)
   - Signs build provenance attestations and attaches `armarito_<version>_linux_amd64.tar.gz`, `armarito_<version>_linux_arm64.tar.gz`, and `checksums.txt` to the GitHub Release.

## Publishing a Pre-Release (e.g. `0.2.0-rc.1`)

You can trigger a pre-release completely through Release Please without manually creating tags:

- **One-off pre-release (via `Release-As`):** Include `Release-As: 0.2.0-rc.1` in the footer of a commit or PR merged to `main` (for example, `git commit --allow-empty -m "chore: cut 0.2.0-rc.1" -m "Release-As: 0.2.0-rc.1"`). Release Please opens a Release PR for `v0.2.0-rc.1`; merging it marks the GitHub Release as a **Pre-release** and publishes `0.2.0-rc.1` and `prerelease` container tags without changing `latest`.
- **Ongoing pre-release series:** Temporarily add `"versioning": "prerelease"`, `"prerelease": true`, and `"prerelease-type": "rc"` under `"."` in [release-please-config.json](release-please-config.json), then remove those three lines when ready to cut the stable release.

## Repository Setup Notes

- In **Settings > Actions > General > Workflow permissions**, enable **Allow GitHub Actions to create and approve pull requests** so `release-please-action` can open Release PRs using `GITHUB_TOKEN`.
- PRs opened with `GITHUB_TOKEN` do not automatically trigger `pull_request` workflows; close and reopen the Release PR if required status checks need to run on it.
- On the very first push to GitHub Container Registry, set both `armarito` and `armarito-ha` packages to **Public** visibility in GitHub Packages settings so users and Home Assistant can pull them without authentication.

> **Note for Home Assistant App users:** Because Release Please updates `version:` in [armarito/config.yaml](armarito/config.yaml) on `main`, Home Assistant installations tracking `main` will see whatever version is merged in the Release PR. Keep `main` on stable releases unless you want Home Assistant testers to pick up pre-release versions too.
