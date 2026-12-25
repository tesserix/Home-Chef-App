import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';

const root = join(__dirname, '../../../..');
const dirs = [
  ...['customer', 'vendor', 'delivery', 'admin'].flatMap((app) => [
    `apps/mobile-${app}/app`,
    `apps/mobile-${app}/components`,
  ]),
  'packages/mobile-shared/src',
];

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === '__mocks__' ? [] : sources(path);
    return /(?<!\.test)\.tsx$/.test(entry.name) ? [path] : [];
  });
}

const files = dirs
  .flatMap((dir) => sources(join(root, dir)))
  .map((path) => ({ name: relative(root, path), code: readFileSync(path, 'utf8') }));

// Chat threads: the composer sits outside the list and the screen itself lifts.
const chatThreads = [
  'apps/mobile-customer/app/order/[id]/messages.tsx',
  'apps/mobile-vendor/app/support/[id].tsx',
];

const offenders = (broken: (code: string) => boolean) =>
  files.filter(({ code }) => broken(code)).map(({ name }) => name);

describe('keyboard coverage', () => {
  it('uses the keyboard-controller KeyboardAvoidingView, which also works on Android', () => {
    const fromReactNative = /import\s*{[^}]*\bKeyboardAvoidingView\b[^}]*}\s*from\s*['"]react-native['"]/;
    expect(offenders((code) => fromReactNative.test(code))).toEqual([]);
  });

  it('never puts text inputs in a plain vertical ScrollView', () => {
    const hasInput = /<(TextInput|Input)\b/;
    const plainScrollView = /<ScrollView\b(?![^>]*\bhorizontal\b)/;
    const broken = offenders((code) => hasInput.test(code) && plainScrollView.test(code));
    expect(broken.filter((name) => !chatThreads.includes(name))).toEqual([]);
  });
});
