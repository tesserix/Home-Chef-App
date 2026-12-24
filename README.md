# HomeChef

[![Regional checks](https://github.com/tesserix/Home-Chef-App/actions/workflows/homechef-regional-checks.yml/badge.svg?branch=main)](https://github.com/tesserix/Home-Chef-App/actions/workflows/homechef-regional-checks.yml)
[![Checks](https://github.com/tesserix/Home-Chef-App/actions/workflows/homechef-checks.yml/badge.svg?branch=main)](https://github.com/tesserix/Home-Chef-App/actions/workflows/homechef-checks.yml)

Food-delivery platform at [fe3dr.com](https://fe3dr.com) — home chefs cook,
drivers deliver, customers order. Go / Gin backend, a Next.js marketing site
(`web-landing`), two React ops SPAs (vendor / delivery), and three
Expo mobile apps — the customer storefront is mobile-first for now (the
`apps/web` customer SPA is temporarily **disabled** / paused, planned to return;
see `apps/web/SUNSET.md`). Deployed on AWS (see Deployment).

---

[Fe3dr chef onboarding assistant — design, AWS runtime, safeguards and rollout](docs/chef-assist.md)

## Stack at a glance

| Layer          | Tech                                                        |
|----------------|-------------------------------------------------------------|
| Backend API    | Go 1.26.1, Gin, GORM, PostgreSQL 16, Redis 7, NATS 2.10 JS  |
| Web apps       | React 19, Vite 8, Tailwind v4, Radix UI, TanStack Query (ops SPAs); Next.js for `web-landing` |
| Mobile         | Expo (React Native), `@tesserix/native` design system       |
| Auth           | Google Identity Platform (GIP) via `apps/auth-bff` (3 tenant pools) |
| Payments       | Cashfree Payments (Easy Split at payout release)            |
| Messaging      | NATS JetStream — `orders.*`, `chef.*`, `delivery.*`, etc.   |
| Storage        | GCS (images), GCP Secret Manager (secrets)                  |
| Deploy         | AWS: ECR images on ECS Fargate (`infra/aws/`)               |

---

## Repo layout

```
Home-Chef-App/
├── apps/
│   ├── api/                 Go / Gin backend (port 8080)
│   ├── web/                 Customer SPA — DISABLED / paused (planned to return; see apps/web/SUNSET.md)
│   ├── web-landing/         Next.js marketing site — fe3dr.com
│   ├── vendor-portal/       Chef / vendor SPA — vendors.fe3dr.com
│   ├── delivery-portal/     Driver SPA — delivery.fe3dr.com
│   ├── mobile-customer/     Expo (iOS + Android) — customer storefront
│   ├── mobile-vendor/       Expo (iOS + Android)
│   └── mobile-delivery/     Expo (iOS + Android)
├── packages/                Shared TS libs (mobile-shared, etc.)
├── docker-compose.yml       Local stack — Postgres, Redis, NATS, API
├── pnpm-workspace.yaml      Workspace definition (apps/* + packages/*)
└── .github/workflows/       CI checks, AWS development build, mobile builds
```

Each app has its own `Dockerfile` — all built from the monorepo root
with `pnpm --filter` (frontends) or their own `go.mod` (api).

---

## Prerequisites

- Node.js ≥ 22
- pnpm ≥ 9
- Go 1.26.1
- Docker + Docker Compose
- `gcloud` CLI (for pulling `prod-ghcr-token` from GCP Secret Manager)

## Install

The frontends depend on `@tesserix/web` which is published to GitHub
Packages, so install needs a read-scoped token:

```bash
NODE_AUTH_TOKEN=$(gcloud secrets versions access latest \
    --secret=prod-ghcr-token --project=tesseracthub-480811) \
  pnpm install
```

## Local dev

One-shot full-stack via Docker Compose (Postgres, Redis, NATS, API):

```bash
docker compose up -d
```

Then run the frontends directly so Vite HMR works:

```bash
pnpm dev:landing     # @homechef/web-landing  → http://localhost:5173 (fe3dr.com marketing)
pnpm dev:vendor      # @homechef/vendor-portal
pnpm dev:delivery    # @homechef/delivery-portal
pnpm dev:api         # Go backend (also runs in compose, this is for edits)
```

The customer storefront is the `mobile-customer` Expo app (see below) for now —
the `pnpm dev` / `apps/web` customer SPA is temporarily disabled (paused, planned
to return), so it is not built or deployed at the moment.

Mobile apps (each opens Expo Dev Tools):

```bash
pnpm dev:customer
pnpm dev:mobile-vendor
pnpm dev:mobile-delivery
```

### Mobile auth (GIP / Firebase) setup — one-time

Each mobile app authenticates against Google Identity Platform via
`@react-native-firebase/auth` and `@react-native-google-signin/google-signin`.
Before you can run any mobile app you need:

1. **Per-app env vars.** Copy `apps/mobile-{customer,vendor,delivery}/.env.example`
   to `.env.local` in the same directory and fill in:
   - `EXPO_PUBLIC_BFF_URL` — the auth-bff base URL (local: `http://localhost:8081`)
   - `EXPO_PUBLIC_GIP_TENANT_ID` — already set per-app in the example file
   - `EXPO_PUBLIC_GIP_API_KEY` — `gcloud secrets versions access latest --secret=prod-homechef-gip-web-api-key`
   - `EXPO_PUBLIC_GOOGLE_WEB_CLIENT_ID` and `EXPO_PUBLIC_GOOGLE_IOS_CLIENT_ID` —
     from GCP Console → APIs & Services → Credentials → `home-chief-web`.

2. **Firebase config files** (one per app per platform). These are NOT in the
   repo. From the Firebase Console (project `tesseracthub-480811`):
   - Download `google-services.json` and place at
     `apps/mobile-{customer,vendor,delivery}/google-services.json` (Android).
   - Download `GoogleService-Info.plist` and place at
     `apps/mobile-{customer,vendor,delivery}/GoogleService-Info.plist` (iOS).
   - Reference both in each app's `app.config.ts` under the `android` /
     `ios` blocks.

3. **EAS builds.** Expo Application Services does not read `.env*` files at
   build time. Mirror every `EXPO_PUBLIC_*` var into the build profile's
   `env` block in each `eas.json`. Firebase config files can be committed
   (they contain no real secrets) or injected via `eas secrets`.

## Lint / typecheck / test

```bash
pnpm lint              # ESLint across every workspace
pnpm typecheck         # tsc --noEmit across every TS workspace
pnpm test              # vitest across every workspace (frontends)
cd apps/api && go test ./...   # backend tests
```

Formatting is Prettier + `prettier-plugin-tailwindcss`; run
`pnpm format` before committing.

---

## Deployment

HomeChef runs on AWS. The former GKE deployment (GHCR images, Kargo, ArgoCD) is retired.

| Environment | How it ships | Details |
|---|---|---|
| Development | `homechef-aws-build.yml` (manual) builds and scans images into ECR | [`infra/aws/DEVELOPMENT-RUNTIME.md`](infra/aws/DEVELOPMENT-RUNTIME.md) |
| Production | Terraform with immutable ECR digests; reviewed plan, applied by hand | [`infra/aws/production/README.md`](infra/aws/production/README.md) |

Production currently serves the mobile API only; the web apps are served in development.
Scheduled jobs run from EventBridge Scheduler through SQS (`infra/aws/production/jobs.tf`).

---

## Required repo secrets

| Secret             | Used by                                 |
|--------------------|-----------------------------------------|
| `PKG_READ_TOKEN`   | Installing `@tesserix/web` from GHCR    |
| `NPM_TOKEN`        | BuildKit secret mount in every frontend Dockerfile |
