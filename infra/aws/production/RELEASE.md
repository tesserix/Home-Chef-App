# Fe3dr production verification, 23 December 2026

The source is based on Home-Chef-App 1f731a6d and aws-foundation e5447b0. Preserve both worktrees together. The production container references in runtime.tf are immutable digests. They include local release work and are not reproducible from the original commit alone.

## Production checks

- Verified management account 329930151578, OrganizationAccountAccessRole into 838547582458 and assumption of fe3dr-production-deploy for ECR.
- Ran terraform init, validate, test, plan and reviewed saved applies for the production network, Cognito, repositories, private service and database setup. Excluded unrelated parameter group drift in shared/prod. The source for development IAM lives at shared/development/fe3dr-deploy in aws-foundation. Only that role and policy were applied in development.
- Verified Postgres 17.9 over TLS through SSM, the absence of pre-existing Fe3dr objects, and database ownership after initialization. PostgreSQL required the owner to enable database connections. Completed that step under the owner role and removed temporary SET permission. Verified the application role, six connections maximum, no public access, and a TLS application login before reconciling the Terraform bootstrap marker. No historical data restored.
- Verified 124 application tables and three country records. Both API and BFF logged listening status. Check the tracing, Google Secret Manager and optional ChefBook index warnings before release.
- SST production diff reads the existing Terraform-managed targets. The deployment roles do not provide blanket infrastructure administration.
- Verified all 12 origin checks before DNS import and all 12 public checks afterward. Both proxied names now target the AWS load balancer. Prior DNS records are in ~/Fe3dr-release-20261223/cloudflare-before.json.
- Registered Google and Apple with the production Cognito domain and verified the three expected authorization redirects. Android is Google-only in the app and pool client settings. Test full sessions, refresh, logout and payments on device.
- Google Play accepted internal build 30. Apple accepted TestFlight upload 72. No public release requested.

## Local verification commands

- In apps/api, go test ./...
- In apps/auth-bff, go test -tags integration ./...
- In packages/mobile-shared, pnpm test
- In apps/mobile-customer, pnpm exec expo install --check, npx expo-doctor, pnpm exec tsc --noEmit, pnpm test --runInBand, pnpm exec expo export --platform all
- In infra/aws/sst, npm test and npm run diff:production
- In infra/aws/production, terraform validate, terraform test, python3 -m unittest test_database and node --test mobile.test.mjs
- At the application root, node --test scripts/eas-private-packages.test.cjs and git diff --check

The pnpm production audit reported three high and six moderate advisories in the workspace. Review domutils, plist and semver dependency chains. Avoid blind major-version overrides of native build dependencies.

## Store and runtime notes

- Fe3dr: Homemade Food (6780689976) was restored with limited access for TestFlight. The public version remained in Prepare for Submission. Internal Testing includes the owner. Fe3dr Beta is an external email-only group with two members. Apple confirmed delivery with warning ITMS-90725 about SDK requirements starting April 2027.
- A generic authentication image in revision 2 failed to read the AWS product registry at startup. Revision 3 uses infra/aws/Dockerfile.auth-bff. The original task stayed available while the service changed revisions. Do not use revision 2 for recovery.
- Verify a real provider login on each platform before public distribution. No tester credentials or payment data were used in automated checks.

## Admin and Vendor production rollout

- ECS revision 4 completed with one running task and zero failed tasks. CloudWatch showed NATS connected and the outbox relay started. New customer and admin account creation queues a notification to #fe3dr-support. Confirm delivery during the first real signup.
- The three branded domains passed seven provider redirect checks. The final Terraform plan reported no changes. Signed fixture tests cover customer, Admin and Vendor client isolation. Verify provider completion and authenticated API calls on device.
- Admin and Vendor have Full Access in App Store Connect. Production Admin login independently requires a verified allowlisted email.

## GitHub Actions test distribution

Use the Fe3dr Mobile GitHub workflow on main after the release changes are merged. Choose production, iOS and all for Customer, Admin and Vendor. Enable submit for TestFlight. For Google Play internal testing select Customer and Android. Leave submit off to retain signed artifacts for 14 days without sending them to either store.

GitHub hosts the build. The EAS CLI runs with `--local` inside the disposable runner, using existing project signing credentials and remote build numbers. The preview builder choice does not affect production. Keep EXPO_TOKEN and NPM_TOKEN configured in GitHub Actions. EAS Submit transfers the verified archive to the existing store record. It does not submit an iOS app for public review.

The xcode-27 runner selects Xcode 27.2, matching Mark8ly. It must report an iPhoneOS 27 SDK. Check the signed archive's DTSDKName in the job log and verify the build in TestFlight after processing. The December customer build 72 used SDK 26.5 and received ITMS-90725. Do not build or upload releases from development Macs.

### TestFlight runner fallback

If GitHub reports that the hosted runner never acquired the job and zero steps ran, leave the 120-minute execution timeout unchanged. Confirm no submission started. Dispatch the same workflow on main with the intended app, ios, production, submit and ios_fallback enabled. Selecting all apps for iOS includes Vendor, Customer, Admin and Delivery. This selects GitHub macos-26 with Xcode 26.6 for that combination only. Both the installed SDK and signed archive must match iOS 26. Apple can issue ITMS-90725. This fallback expires on 1 April 2027 UTC ahead of the SDK change. Keep Xcode 27.2 as the default. Verify the build number in App Store Connect and add only Vendor to Fe3dr Vendor Beta for external review.

Vendor exception following ITMS-90725 on build 67 — always use the hosted
Xcode 27 runner, including mixed app builds. Verify the archive SDK before
upload. Use Fe3dr Vendor TestFlight groups on the processed build number,
first in inspection mode, then with assignment enabled for Internal Testing
and Fe3dr Vendor Beta. Do not change Sales or submit a public version.
