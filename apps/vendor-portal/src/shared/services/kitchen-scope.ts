import { useAuthStore } from '@/app/store/auth-store';
import { kitchenPath, type Kitchen } from '../../../../../packages/chef-assist/kitchen-team';
export * from '../../../../../packages/chef-assist/kitchen-team';

function key() {
  return 'vendor.kitchen.' + useAuthStore.getState().user?.id;
}

export function currentKitchen(): Kitchen | undefined {
  if (typeof window === 'undefined') return;
  const stored = sessionStorage.getItem(key());
  if (stored) return JSON.parse(stored) as Kitchen;
}

export function chooseKitchen(k?: Kitchen) {
  if (k) sessionStorage.setItem(key(), JSON.stringify(k));
  else sessionStorage.removeItem(key());
  window.location.replace(k?.role === 'chef' && k.verified ? '/orders' : '/dashboard');
}

export function scoped(path: string) {
  return kitchenPath(path, currentKitchen()?.id ?? '');
}
