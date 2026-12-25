import { useKitchen } from '../../store/kitchen';
import { Tabs } from 'expo-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import PendingScreen from '../(onboarding)/pending';
import {
  LayoutDashboard,
  ClipboardList,
  UtensilsCrossed,
  MoreHorizontal,
} from 'lucide-react-native';
import { Dock } from '../../components/navigation/Dock';
import { useLiveUpdates } from '../../hooks/useLiveUpdates';

// The floating dock (components/navigation/Dock) is the app's tab bar. It
// renders its own icons from the route name, so the `tabBarIcon` options
// below are unused by the custom `tabBar` — they're kept for screen
// registration parity and cost nothing (Dock ignores them).
export default function VendorTabsLayout() {
  const { data } = useQuery({
    queryKey: ['chef', 'onboarding', 'status'],
    queryFn: () => api.get<{ status: string }>('/chef/onboarding/status'),
    enabled: false, // observe the root auth check without a second fetch
  });
  const status = data?.data.status;
  if (status === 'pending_review' || status === 'submitted') return <PendingScreen />;
  return status === 'verified' ? <ApprovedTabs /> : null;
}

function ApprovedTabs() {
  // One user-scoped stream for the whole tab stack: a new order, a customer approving a
  // plan, a refund landing in the queue all arrive pushed. Mounted here rather than per
  // screen so it survives tab switches and only ever opens one connection.
  const kitchen = useKitchen(s => s.selected);
  useLiveUpdates(!kitchen || kitchen.primary);

  return (
    <Tabs
      tabBar={(props) => <Dock {...props} />}
      screenOptions={{
        headerShown: false,
      }}
    >
      <Tabs.Screen
        name="index"
        options={{
          title: 'Dashboard',
          tabBarIcon: ({ color, focused, size }) => (
            <LayoutDashboard
              size={size}
              color={String(color)}
              strokeWidth={focused ? 2.4 : 2}
            />
          ),
        }}
      />
      <Tabs.Screen
        name="orders"
        options={{
          title: 'Orders',
          tabBarIcon: ({ color, focused, size }) => (
            <ClipboardList
              size={size}
              color={String(color)}
              strokeWidth={focused ? 2.4 : 2}
            />
          ),
        }}
      />
      <Tabs.Screen
        name="menu"
        options={{
          title: 'Menu',
          tabBarIcon: ({ color, focused, size }) => (
            <UtensilsCrossed
              size={size}
              color={String(color)}
              strokeWidth={focused ? 2.4 : 2}
            />
          ),
        }}
      />
      <Tabs.Screen
        name="more"
        options={{
          title: 'More',
          tabBarIcon: ({ color, focused, size }) => (
            <MoreHorizontal
              size={size}
              color={String(color)}
              strokeWidth={focused ? 2.4 : 2}
            />
          ),
        }}
      />
    </Tabs>
  );
}
