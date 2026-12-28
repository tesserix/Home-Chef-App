import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';

const eas = JSON.parse(readFileSync(new URL('../../../apps/mobile-customer/eas.json', import.meta.url)));
test('store builds use distinct Cognito clients and route sessions through the BFF', () => {
  const { env, ios, android } = eas.build.production;
  assert.equal(env.EXPO_PUBLIC_API_URL, 'https://fe3dr.com/bff/api');
  assert.equal(env.EXPO_PUBLIC_BFF_URL, 'https://fe3dr.com');
  assert.equal(env.EXPO_PUBLIC_COGNITO_DOMAIN, 'https://login.fe3dr.com');
  for (const platform of [ios, android]) assert.match(platform.env.EXPO_PUBLIC_COGNITO_CLIENT_ID, /^[a-z0-9]{1,128}$/);
  assert.notEqual(ios.env.EXPO_PUBLIC_COGNITO_CLIENT_ID, android.env.EXPO_PUBLIC_COGNITO_CLIENT_ID);
});

test('admin uses its own production client, authenticated v1 routes and TestFlight record', () => {
  const admin = JSON.parse(readFileSync(new URL('../../../apps/mobile-admin/eas.json', import.meta.url)));
  const app = JSON.parse(readFileSync(new URL('../../../apps/mobile-admin/app.json', import.meta.url))).expo;
  const { env } = admin.build.production;
  assert.equal(env.EXPO_PUBLIC_API_URL, 'https://fe3dr.com/bff/api/v1');
  assert.equal(env.EXPO_PUBLIC_BFF_URL, 'https://fe3dr.com');
  assert.equal(env.EXPO_PUBLIC_AUTH_POOL, 'internal');
  assert.equal(env.EXPO_PUBLIC_COGNITO_DOMAIN, eas.build.production.env.EXPO_PUBLIC_COGNITO_DOMAIN);
  assert.match(env.EXPO_PUBLIC_COGNITO_CLIENT_ID, /^[a-z0-9]{1,128}$/);
  for (const platform of ['ios','android']) assert.notEqual(env.EXPO_PUBLIC_COGNITO_CLIENT_ID, eas.build.production[platform].env.EXPO_PUBLIC_COGNITO_CLIENT_ID);
  assert.equal(app.scheme, 'homechef-admin');
  assert.equal(app.ios.bundleIdentifier, 'com.tesserix.homechef.admin');
  assert.equal(admin.submit.production.ios.ascAppId, '6851064571');
  assert.equal(app.icon, './assets/icon.png');
});

test('vendor uses its own production client, authenticated v1 routes and TestFlight record', () => {
  const vendor = JSON.parse(readFileSync(new URL('../../../apps/mobile-vendor/eas.json', import.meta.url)));
  const app = JSON.parse(readFileSync(new URL('../../../apps/mobile-vendor/app.json', import.meta.url))).expo;
  const { env } = vendor.build.production;
  assert.equal(env.EXPO_PUBLIC_API_URL, 'https://fe3dr.com/bff/api/v1');
  assert.equal(env.EXPO_PUBLIC_BFF_URL, 'https://fe3dr.com');
  assert.equal(env.EXPO_PUBLIC_AUTH_POOL, 'business');
  assert.equal(env.EXPO_PUBLIC_COGNITO_DOMAIN, eas.build.production.env.EXPO_PUBLIC_COGNITO_DOMAIN);
  assert.match(env.EXPO_PUBLIC_COGNITO_CLIENT_ID, /^[a-z0-9]{1,128}$/);
  for (const platform of ['ios','android']) assert.notEqual(env.EXPO_PUBLIC_COGNITO_CLIENT_ID, eas.build.production[platform].env.EXPO_PUBLIC_COGNITO_CLIENT_ID);
  const admin = JSON.parse(readFileSync(new URL('../../../apps/mobile-admin/eas.json', import.meta.url)));
  assert.notEqual(env.EXPO_PUBLIC_COGNITO_CLIENT_ID, admin.build.production.env.EXPO_PUBLIC_COGNITO_CLIENT_ID);
  assert.equal(app.scheme, 'homechef-vendor');
  assert.equal(app.ios.bundleIdentifier, 'com.tesserix.homechef.vendor');
  assert.equal(vendor.submit.production.ios.ascAppId, '6780689641');
  assert.equal(app.icon, './assets/icon.png');
});

test('production runs on GitHub and checks the signed SDK before TestFlight', () => {
  const workflow = readFileSync(new URL('../../../.github/workflows/homechef-mobile-build.yml', import.meta.url), 'utf8');
  assert.match(workflow, /matrix.platform == 'ios' && 'xcode-27'/);
  assert.match(workflow, /eas build --local --platform "\$PLATFORM" --profile production/);
  assert.doesNotMatch(workflow, /--auto-submit/);
  assert.match(workflow, /DTSDKName[\s\S]*iphoneos\$EXPECTED_IOS_SDK[\s\S]*--no-auto-testflight-setup[\s\S]*eas submit/);
  assert.match(workflow, /GITHUB_REF.*refs\/heads\/main/);
});

test('GitHub releases match Mark8ly toolchain and retain Fe3dr package access', () => {
  const workflow = readFileSync(new URL('../../../.github/workflows/homechef-mobile-build.yml', import.meta.url), 'utf8');
  assert.match(workflow, /setup-xcode@[a-f0-9]{40}[\s\S]*xcode-version: "27\.2"[\s\S]*xcrun --sdk iphoneos/);
  assert.match(workflow, /Build production on the GitHub runner[\s\S]*HOMECHEF_GITHUB_PACKAGES_TOKEN: \$\{\{ secrets.NPM_TOKEN \}\}/);
  assert.match(workflow, /--path "\$SIGNED_ARTIFACT"/);
  assert.match(workflow, /cancel-in-progress: false/);
  assert.match(workflow, /retention-days: 14/);
  assert.match(workflow, /test ! -f .env/);
});

test('mobile login uses hosted Cognito without legacy auth dependencies or keys', () => {
  for (const name of ['admin','customer','vendor','delivery']) {
    for (const file of ['app.json','eas.json','package.json']) {
      const raw = readFileSync(new URL(`../../../apps/mobile-${name}/${file}`, import.meta.url), 'utf8');
      assert.equal(/@react-native-firebase\/auth|@react-native-google-signin|EXPO_PUBLIC_(GIP|ZITADEL|GOOGLE_)/i.test(raw), false, name + '/' + file);
    }
  }
});

test('federated accounts have no password reset routes or account actions', () => {
  for (const screen of ['customer/app/(tabs)/profile','vendor/app/settings','vendor/app/_layout','delivery/app/driver-settings']) {
    const source = readFileSync(new URL(`../../../apps/mobile-${screen}.tsx`, import.meta.url), 'utf8');
    assert.equal(/forgot-password|hasPasswordProvider|handleChangePassword/.test(source), false, screen);
  }
});

test('Admin does not request an update runtime without expo-updates', () => {
  const app = JSON.parse(readFileSync(new URL('../../../apps/mobile-admin/app.json', import.meta.url))).expo;
  const pkg = JSON.parse(readFileSync(new URL('../../../apps/mobile-admin/package.json', import.meta.url)));
  if (!pkg.dependencies['expo-updates']) {
    assert.equal(app.runtimeVersion, undefined);
    const profiles = JSON.parse(readFileSync(new URL('../../../apps/mobile-admin/eas.json', import.meta.url))).build;
    for (const profile of Object.values(profiles)) assert.equal(profile.channel, undefined);
  }
});

test('Delivery uses an isolated production Cognito client and delivery callback', () => {
  const config = JSON.parse(readFileSync(new URL('../../../apps/mobile-delivery/eas.json', import.meta.url)));
  const app = JSON.parse(readFileSync(new URL('../../../apps/mobile-delivery/app.json', import.meta.url))).expo;
  const {env} = config.build.production;
  assert.equal(env.EXPO_PUBLIC_AUTH_POOL, 'delivery');
  assert.equal(env.EXPO_PUBLIC_COGNITO_CLIENT_ID, '7qlstib6vkqmcbo76u7pjedlnl');
  assert.equal(env.EXPO_PUBLIC_COGNITO_DOMAIN, 'https://login.fe3dr.com');
  assert.equal(app.scheme, 'homechef-delivery');
  assert.equal(app.ios.usesAppleSignIn, true);
  assert.equal(config.submit.production.ios.ascAppId, '6851175936'); assert.equal(config.build.production.autoIncrement, true);
});

test('Vendor TestFlight always uses SDK 27 even in a mixed fallback matrix', () => {
  const workflow = readFileSync(new URL('../../../.github/workflows/homechef-mobile-build.yml', import.meta.url), 'utf8');
  assert.match(workflow, /ios_fallback:[\s\S]*?default: false/);
  assert.equal((workflow.match(/inputs.ios_fallback && matrix.app != 'vendor'/g) ?? []).length, 2);
  assert.equal((workflow.match(/inputs.ios_fallback/g) ?? []).length, 2);
  assert.match(workflow, /EXPECTED_IOS_SDK: .*&& '26' \|\| '27'/);
  assert.match(workflow, /show-sdk-version.*== "\$EXPECTED_IOS_SDK"\.\*/);
  assert.match(workflow, /xcode-version: "26\.6"/);
  assert.match(workflow, /\[\[ "\$sdk" == "iphoneos\$EXPECTED_IOS_SDK"\.\* \]\]/);
  assert.match(workflow, /20270401/);
});

test('iOS TestFlight matrix can include all four roles on GitHub',()=>{
 const workflow=readFileSync(new URL('../../../.github/workflows/homechef-mobile-build.yml',import.meta.url),'utf8');
 assert.match(workflow,/inputs.profile == 'production' && inputs.platform != 'ios'/);
 assert.match(workflow,/inputs.ios_fallback && matrix.app != 'vendor' && inputs.platform == 'ios' && inputs.profile == 'production' && 'macos-26'/);
});

test('vendor production test APK pins the business login and cannot submit', () => {
  const profiles = JSON.parse(readFileSync(new URL('../../../apps/mobile-vendor/eas.json', import.meta.url))).build;
  const apk = profiles['prod-sim'];
  for (const key of ['EXPO_PUBLIC_API_URL','EXPO_PUBLIC_BFF_URL','EXPO_PUBLIC_AUTH_POOL','EXPO_PUBLIC_COGNITO_CLIENT_ID','EXPO_PUBLIC_COGNITO_DOMAIN']) {
    assert.equal(apk.env[key], profiles.production.env[key]);
  }
  assert.equal(apk.android.buildType, 'apk');
  assert.equal(apk.distribution, 'internal');
  const workflow = readFileSync(new URL('../../../.github/workflows/homechef-mobile-build.yml', import.meta.url),'utf8');
  assert.match(workflow, /\[\[ "\$APP" == vendor && "\$PLATFORM" == android && "\$BUILDER" == github-android && "\$SUBMIT" == false \]\]/);
});

test('serialize releases for the same app and platform across matrix and single dispatches', () => {
  const workflow = readFileSync(new URL('../../../.github/workflows/homechef-mobile-build.yml', import.meta.url), 'utf8');
  assert.match(workflow, /jobs:[\s\S]*concurrency:[\s\S]*format\('fe3dr-mobile-release-\{0\}-\{1\}', matrix.app, matrix.platform\)/);
});

test('iOS production simulators use store login on the hosted builder without submission', () => {
  const profiles = JSON.parse(readFileSync(new URL('../../../apps/mobile-vendor/eas.json', import.meta.url))).build;
  const customer = JSON.parse(readFileSync(new URL('../../../apps/mobile-customer/eas.json', import.meta.url))).build;
  for (const app of [profiles, customer]) {
    const sim = app['prod-sim'];
    assert.equal(sim.ios.simulator, true);
    const env = profile => ({ ...profile.env, ...profile.ios.env });
    for (const key of ['EXPO_PUBLIC_API_URL', 'EXPO_PUBLIC_BFF_URL', 'EXPO_PUBLIC_COGNITO_DOMAIN', 'EXPO_PUBLIC_COGNITO_CLIENT_ID']) {
      assert.ok(env(app.production)[key], key);
      assert.ok(env(sim)[key] === env(app.production)[key], key);
    }
  }
  const workflow = readFileSync(new URL('../../../.github/workflows/homechef-mobile-build.yml', import.meta.url), 'utf8');
  assert.ok(workflow.includes('[[ ( "$APP" == customer || "$APP" == vendor ) && "$BUILDER" == github-ios-simulator && "$SUBMIT" == false ]]'));
  assert.equal(workflow.match(/if \[\[ "\$PROFILE" == prod-sim && "\$PLATFORM" == android \]\]; then/g)?.length, 2);
});
