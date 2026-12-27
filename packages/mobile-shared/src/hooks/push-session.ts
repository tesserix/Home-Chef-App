// A layout can unmount for biometric lock or a kitchen switch. Only explicit
// session teardown should remove the server's registration for this install.
let detach: (() => Promise<void>) | undefined;

export function bindPushSession(cleanup: () => Promise<void>) {
  detach = cleanup;
}

export async function endPushSession() {
  const cleanup = detach;
  detach = undefined;
  await cleanup?.();
}
