# Fe3dr Admin (mobile-admin)

Native admin/owner console for the Home Chef platform — iOS + Android, built
with Expo (React Native), `@tesserix/native`, and `@homechef/mobile-shared`. It
mirrors the web admin portal's capabilities and talks to the same Go API via the
auth-bff (`/auth/auto-login` for the session, `/api/v1/admin/*` for data).

## Features

- **Dashboard** — platform stats (revenue, orders, chefs, users), pending
  approvals callout, recent activity.
- **Chefs / Kitchens** — search + filter, detail, verify / reject / suspend.
- **Orders** — search + filter, full order detail (items, totals, customer, chef).
- **Approvals** — kitchen/document review queue with approve / reject /
  request-info, plus the home-chef review aids (non-home-kitchen +
  FSSAI-looks-commercial warnings).
- **Users** — search + filter, suspend / activate, jump to wallet.
- **FSSAI Lockouts** — locked & overridden lists, grant / clear temporary overrides.
- **Reviews** — moderate (hide with reason / unhide).
- **Wallets** — look up a customer wallet, view the ledger, credit / debit adjust.
- **Meal Plans** — subscription oversight (read-only).
- **Delivery** — fleet stats, partners, deliveries.
- **Staff** — team list, invite, deactivate / reactivate.
- **Analytics** — overview + orders-by-status.
- **Settings** — platform settings (read) + account.

## Production authentication

The production and prod-sim profiles use the Admin Cognito client with PKCE.
Google and Apple sign-in start at https://admin-login.fe3dr.com and return to
`homechef-admin:/auth/callback`. The BFF at https://fe3dr.com checks the signed
identity and internal email allowlist before issuing a session. API requests
use `/bff/api/v1`. TestFlight membership does not grant production access.

Install dependencies with `pnpm install` at the workspace root. For simulator
testing against production use `eas build --profile prod-sim --platform ios --local`.
Use authorized accounts only. Writes affect production data.
