# Dependency upgrade — 12 December 2026

Released versions were checked against go.dev, npm and GitHub Packages. The upgrade was isolated from the original workspace's uncommitted changes and based on origin/main at df2d59f4.

| Component | Version |
| --- | --- |
| Go (both services and CI) | 1.27.5 |
| Node.js (CI and frontend builders) | 26.15.0 |
| pnpm | 12.29.0 |
| Next.js | 16.5.1 |
| React / React DOM, web | 19.3.1 |
| Expo | 58.1.2 |
| React / React DOM, mobile | 19.3.0 (Expo bundled version) |
| React Native | 0.88.2 (Expo bundled version) |
| Vite | 8.4.2 |
| Vitest | 5.1.2 |
| TypeScript | 6.0.3 |

All workspace manifests and both Go module graphs were updated. pnpm 12 settings, dependency patches and build-script permissions live in pnpm-workspace.yaml. The obsolete standalone npm lockfile in mobile-shared was removed; the root pnpm lockfile is authoritative. image-size 2.3.0 replaces the locally patched 1.2.1; malformed ICNS, JXL and HEIF cases still run through the public parser in bounded child processes.

## Compatibility constraints

- Expo's bundled React Native, React, Stripe, AsyncStorage, gesture, animation and worklet versions remain aligned rather than independently upgrading native libraries beyond SDK 58 support.
- TypeScript 7 is outside typescript-eslint 8.75.0's supported range (<6.1.0).
- NativeWind 4 requires the Tailwind 3 pipeline; mobile uses Tailwind 3.4.19 and Babel 7.29.17. Web uses Tailwind 4.3.5.
- @tesserix/web 2.1.0 supports framer-motion 11/12; web apps use the latest 12.x release, 12.43.0.
- React Native Firebase stays on the compatible 24.x API. Version 27 removes the awaited setTenantId method and FirebaseAuthTypes used by the shared authentication boundary; migrating it needs a separate verified tenant-initialization change.
- The unused jest-expo preset was replaced with explicit Jest 30, babel-jest and babel-preset-expo dependencies, matching the custom test configuration. This also removes an obsolete Jest 29 dependency path.

## Validation

Commands actually run in the isolated worktree:

- Baseline: pnpm install --frozen-lockfile; all existing JS suites, all app typechecks, go test ./... in both Go services.
- Upgrade: pnpm install --no-frozen-lockfile, followed by pnpm install --frozen-lockfile.
- Each web app: pnpm exec tsc --noEmit, pnpm run lint, pnpm run build; Vite suites with pnpm exec vitest run and landing tests with pnpm run test.
- Each mobile app: pnpm exec tsc --noEmit, pnpm exec jest --runInBand --ci, pnpm exec expo install --check, and pnpm exec expo export --platform ios --platform android.
- Shared mobile package: pnpm run test; root node --test tests/security/*.test.mjs.
- Both Go services: go test -race ./..., go vet ./..., go build ./..., govulncheck ./....
- pnpm audit --json reported zero known vulnerabilities. Both govulncheck scans reported no vulnerabilities.
- gofmt -l apps/api apps/auth-bff reported existing formatting differences in untouched Go files; no Go source was changed for the upgrade.

The navigation tests were observed failing against the old navigation API and passing against the Expo 58 migration. Existing lint warnings and nonfatal bundler warnings remain. Mobile export verifies iOS/Android JavaScript and Hermes bundles, not native binary builds or device acceptance. Native dependency changes require new app binaries; fingerprint runtime policies prevent old binaries from receiving incompatible OTA releases.

Local pnpm 9 cannot bootstrap pnpm 12's native binary. Use Corepack with pnpm 12, or npm exec --yes --package=pnpm@12.29.0 -- pnpm install --frozen-lockfile.

Frontend builders use the official Node 26.15.0 multi-platform image pinned by digest; the existing hardened nginx runtime is retained. CI reads .node-version. The local application checks above also ran on Node 26.15.0.
