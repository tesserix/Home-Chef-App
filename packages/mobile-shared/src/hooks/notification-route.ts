export type Audience = 'customer' | 'vendor';
type Payload = Record<string, unknown>;

function id(value: unknown) {
  return typeof value === 'string' && /^[a-zA-Z0-9_-]+$/.test(value) ? value : null;
}

export function notificationRoute(app: Audience, data: Payload, kitchenStatus?: string): string | null {
  const type = typeof data.type === 'string' ? data.type.toLowerCase() : '';
  if (type === "vendor_setup") {
    if (app !== "vendor") return null;
    if (kitchenStatus === "verified") return "/(tabs)/menu";
    if (kitchenStatus === "pending_review" || kitchenStatus === "submitted") return "/(tabs)";
    return "/(onboarding)/personal-info";
  }
  const order = id(data.order_id ?? data.orderId);
  const plan = id(data.meal_plan_id ?? data.mealPlanId ?? data.plan_id ?? data.planId);
  const group = id(data.group_order_id ?? data.groupOrderId ?? data.group_id ?? data.groupId);
  if (app === 'customer' && type === 'refund_choice') return '/meal-plans/refund-choices';
  if (app === 'vendor' && type === 'review_posted') return '/reviews';
  if (group && app === 'customer') return `/group-order/${group}`;
  if (order) return app === 'vendor' ? `/orders/${order}` : `/order/${order}`;
  if (plan) return `/meal-plans/${plan}`;
  if (type.startsWith('meal_plan')) return '/meal-plans';
  if (/security|mfa|sign_in|password/.test(type)) return '/security';

  if (app === 'customer') {
    if (type.includes('loyalty')) return '/loyalty';
    if (type.includes('wallet') || type.includes('refund')) return '/wallet';
    if (type.includes('referral')) return '/referral';
    const chef = id(data.chef_id ?? data.chefId);
    return chef ? `/chef/${chef}` : null;
  }

  // Allow only known destinations from the server, never arbitrary URLs.
  const link = typeof data.deeplink === 'string'
    ? data.deeplink.match(/^homechef-vendor:\/\/\/?(.*)$/)?.[1] : undefined;
  if (type === 'chef_action_required') return '/settings';
  if (type === 'chef_verified') return '/(tabs)';
  if (type === 'document_reviewed') return '/documents/renew';
  if (type === 'cancellation_requested') return '/cancel-requests';
  if (link === '' || type === 'availability_resumed') return '/(tabs)';
  if (link === 'documents/renew' || /fssai|docs_deadline/.test(type)) return '/documents/renew';
  if (link === 'payout' || type === 'chef_payout_reminder' || type === 'payout_reminder') return '/payout';
  if (link === 'earnings' || /statement|earnings|payout|tip_received/.test(type)) return '/earnings';
  if (type.includes('review')) return '/reviews';
  if (type.includes('approval')) return '/admin-requests';
  if (type.includes('order')) return '/(tabs)/orders';
  if (type.includes('referral') || link === 'referral') return '/rewards';
  return null;
}
