import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { Order, OrderItem } from '../types/customer';

export interface OrderListParams {
  page?: number;
  limit?: number;
  status?: string;
}

export interface OrderListResponse {
  data: Order[];
  meta: { total: number; page: number; limit: number };
}

// ─── Wire shapes (apps/api models/order.go OrderResponse / ToResponse) ────────
// The order API does NOT match the customer `Order` type 1:1, so map at this
// hook boundary (same pattern as useChefs / useAddresses). Without the map:
//   • deliveryAddress renders blank (API line1/postalCode vs addressLine1/pincode)
//   • totalAmount is NaN (API field is `total`)
//   • the list's total count is 0 (API key is `pagination`, not `meta`)
// The API carries no chef object/id, so Order.chef stays undefined (the screens
// render it defensively).

interface ApiAddress {
  line1?: string;
  line2?: string;
  city?: string;
  state?: string;
  postalCode?: string;
}

interface ApiOrderItem {
  id?: string;
  menuItemId: string;
  name: string;
  price: number;
  quantity: number;
  bakerySummary?: string;
}

interface ApiOrderChef {
  id: string;
  name: string;
  businessName?: string;
  ownerName?: string;
  imageUrl?: string;
  fssaiLicenseNumber?: string;
  gstin?: string;
  state?: string;
}

interface ApiOrder {
  currency?: string;
  id: string;
  orderNumber: string;
  status: Order['status'];
  paymentMethod?: string;
  paymentStatus?: Order['paymentStatus'];
  total?: number;
  fulfillmentType?: Order['fulfillmentType'];
  source?: Order['source'];
  deliveryFee?: number;
  deliveryFeeFinal?: number;
  platformFee?: number;
  subtotal?: number;
  tip?: number;
  tax?: number;
  taxRate?: number;
  taxLines?: Order['taxLines'];
  rounding?: number;
  discount?: number;
  readyPhotoUrl?: string;
  items?: ApiOrderItem[];
  deliveryAddress?: ApiAddress;
  chef?: ApiOrderChef;
  requestedFulfillmentAt?: string;
  confirmedFulfillmentAt?: string;
  fulfillmentTimeStatus?: Order['fulfillmentTimeStatus'];
  createdAt: string;
  payoutHoldStatus?: Order['payoutHoldStatus'];
  customerConfirmedAt?: string;
  cancelReason?: string;
  refundAmount?: number;
  // The rails that funded the order and the rails a refund went back on. Total
  // is pre-rail, so without walletApplied/loyaltyApplied a receipt cannot be
  // reconciled against the customer's bank charge (D-12).
  walletApplied?: number;
  loyaltyApplied?: number;
  // Which tip legs this order can actually pay out (#1029). Absent on an older
  // API, which must keep the previous behaviour — so only an explicit `false`
  // hides the tip entry; `undefined` does not.
  tipEligibility?: { chef: boolean; rider: boolean };
  walletRefunded?: number;
  loyaltyRefunded?: number;
  refundedAt?: string;
}

interface ApiOrderListResponse {
  data?: ApiOrder[];
  pagination?: { total?: number; page?: number; limit?: number };
}

function mapOrderItem(i: ApiOrderItem): OrderItem {
  return {
    // The API sends a per-line `id`; carrying it through is what makes the
    // report-issue "which items?" checkboxes selectable (they're disabled
    // without an id).
    id: i.id,
    menuItemId: i.menuItemId,
    name: i.name,
    price: i.price,
    quantity: i.quantity,
    bakerySummary: i.bakerySummary,
  };
}

/**
 * Fetch a short-lived signed URL for the order's receipt PDF (#receipt parity).
 * The mobile app can't save an authenticated blob (no file-system module), so it
 * opens this self-authenticating URL in the in-app browser instead — where iOS
 * gives the customer save / share / print for free.
 */
export async function fetchInvoiceDownloadUrl(orderId: string): Promise<string> {
  const res = await api.get(`/v1/orders/${orderId}/invoice-link`);
  return (res.data as { url: string }).url;
}

function mapOrder(raw: ApiOrder): Order {
  return {
    id: raw.id,
    orderNumber: raw.orderNumber,
    currency: raw.currency,
    status: raw.status,
    paymentMethod: raw.paymentMethod,
    paymentStatus: raw.paymentStatus,
    cancelReason: raw.cancelReason,
    refundAmount: raw.refundAmount,
    walletApplied: raw.walletApplied,
    loyaltyApplied: raw.loyaltyApplied,
    tipEligibility: raw.tipEligibility,
    walletRefunded: raw.walletRefunded,
    loyaltyRefunded: raw.loyaltyRefunded,
    refundedAt: raw.refundedAt,
    // Chef is now sent by the order API (OrderChefResponse: id/name/imageUrl).
    // Fill the rest of the Chef shape with neutral defaults — the order
    // list/detail only render name (and optionally image).
    chef: raw.chef
      ? {
          id: raw.chef.id,
          name: raw.chef.name,
          businessName: raw.chef.businessName,
          ownerName: raw.chef.ownerName,
          fssaiLicenseNumber: raw.chef.fssaiLicenseNumber,
          gstin: raw.chef.gstin,
          state: raw.chef.state,
          imageUrl: raw.chef.imageUrl,
          cuisine: '',
          rating: 0,
          reviewCount: 0,
          isOpen: false,
        }
      : undefined,
    items: (raw.items ?? []).map(mapOrderItem),
    totalAmount: raw.total ?? 0,
    fulfillmentType: raw.fulfillmentType,
    source: raw.source,
    requestedFulfillmentAt: raw.requestedFulfillmentAt,
    confirmedFulfillmentAt: raw.confirmedFulfillmentAt,
    fulfillmentTimeStatus: raw.fulfillmentTimeStatus,
    deliveryFee: raw.deliveryFee,
    deliveryFeeFinal: raw.deliveryFeeFinal,
    platformFee: raw.platformFee,
    subtotal: raw.subtotal,
    tip: raw.tip,
    tax: raw.tax,
    taxRate: raw.taxRate,
    taxLines: raw.taxLines,
    rounding: raw.rounding,
    discount: raw.discount,
    readyPhotoUrl: raw.readyPhotoUrl,
    payoutHoldStatus: raw.payoutHoldStatus,
    customerConfirmedAt: raw.customerConfirmedAt,
    deliveryAddress: {
      addressLine1: raw.deliveryAddress?.line1 ?? '',
      addressLine2: raw.deliveryAddress?.line2 || undefined,
      city: raw.deliveryAddress?.city ?? '',
      state: raw.deliveryAddress?.state ?? '',
      pincode: raw.deliveryAddress?.postalCode ?? '',
    },
    createdAt: raw.createdAt,
  };
}

async function fetchOrders(params: OrderListParams, signal?: AbortSignal): Promise<OrderListResponse> {
  const { data: body } = await api.get<ApiOrderListResponse>('/v1/orders', { params, signal });
  const page = params.page ?? 1;
  const pagination = body?.pagination;
  if (!Array.isArray(body?.data) || (pagination?.page != null && pagination.page !== page) ||
      (page === 1 && body.data.length === 0 && (pagination?.total ?? 0) > 0)) {
    throw new Error('Invalid order history response');
  }
  return {
    data: body.data.map(mapOrder),
    meta: {
      total: pagination?.total ?? body.data.length,
      page,
      limit: pagination?.limit ?? params.limit ?? 20,
    },
  };
}

// Keep the orders prefix for checkout and WebSocket invalidations. Infinite
// history and the home card have different cache shapes and must never alias.
export function useOrderHistory(userId: string | undefined, status?: string) {
  return useInfiniteQuery({
    queryKey: ['orders', 'history', userId, status],
    initialPageParam: 1,
    queryFn: ({ pageParam, signal }) => fetchOrders({ page: pageParam, limit: 20, status }, signal),
    getNextPageParam: ({ data, meta }) =>
      data.length && meta.page * meta.limit < meta.total ? meta.page + 1 : undefined,
    staleTime: 30_000,
  });
}

export function useOrders(
  params: OrderListParams = {},
  opts: { refetchInterval?: number } = {},
) {
  return useQuery<OrderListResponse>({
    queryKey: ['orders', params],
    queryFn: () => fetchOrders(params),
    staleTime: 1000 * 30, // 30 seconds — orders change frequently
    // Opt-in live polling (the home active-order card) so a chef-driven status
    // change shows up without the customer leaving the screen. Off by default
    // for the paginated history list.
    refetchInterval: opts.refetchInterval ?? false,
  });
}

// `pollUntilPaid` keeps refetching while paymentStatus is still pending —
// used by the payment-result screen to pick up the server-side confirmation
// (webhook or verify) even if the client-side verify failed. `pollIntervalMs`
// lets that caller back off the cadence (e.g. after its own grace window)
// without affecting any other `useOrder` caller, which never passes it.
export function useOrder(
  id: string,
  opts: { pollUntilPaid?: boolean; pollIntervalMs?: number } = {},
) {
  return useQuery<{ data: Order }>({
    queryKey: ['order', id],
    queryFn: () =>
      api.get<ApiOrder>(`/v1/orders/${id}`).then((r) => ({ data: mapOrder(r.data) })),
    enabled: !!id,
    // Keep the order live: fast-poll while waiting for payment, then keep the
    // status fresh while the order is in flight (#50 — drives the cooking
    // animation), and stop once it's terminal.
    refetchInterval: (query) => {
      const o = query.state.data?.data;
      if (!o) return false;
      if (opts.pollUntilPaid && o.paymentStatus === 'pending') return opts.pollIntervalMs ?? 2000;
      const active = ['pending', 'accepted', 'preparing', 'ready', 'picked_up', 'delivering'].includes(
        o.status,
      );
      // Fallback cadence: the notification WebSocket (useOrderStatusWS) flips the
      // status within ~1s; this poll only covers a dropped socket, so 5s is a
      // safe floor without being real-time-dependent.
      return active ? 5000 : false;
    },
  });
}
