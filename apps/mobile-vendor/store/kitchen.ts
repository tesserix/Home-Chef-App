import { create } from 'zustand';
import type { Kitchen } from '../lib/kitchen-scope';
import { useAuthStore } from './auth-store';

export const useKitchen = create<{ selected?: Kitchen }>(() => ({}));

useAuthStore.subscribe((next, prev) => {
  if (next.user?.id !== prev.user?.id || !next.isAuthenticated) {
    useKitchen.setState({selected: undefined});
  }
});
