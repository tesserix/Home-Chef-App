import { useQuery } from "@tanstack/react-query";
import { api } from "../lib/api";
import type { ChefPayout } from "../lib/chefPayout";

// ---- API contract types -------------------------------------------------------
// Shape returned by GET /chef/orders/:orderId.

export interface OrderDetailItem {
  id: string;
  name: string;
  quantity: number;
  unitPrice: number;
  lineTotal: number;
  isVeg?: boolean;
  specialInstructions?: string;
  // The configuration a bakery line was ordered with, as one line of text —
  // the chef bakes from this (#1065).
  bakerySummary?: string;
  // Per-line cancellation state — populated by the backend after a
  // chef triggers POST /chef/orders/:id/items/:itemId/cancel. The
  // detail screen renders cancelled lines with strikethrough + a
  // "Refunded ₹X" badge so the chef sees what's still in prep.
  isCancelled?: boolean;
  cancelledReason?: string;
  cancelledAt?: string | null;
  refundAmount?: number;
}

export interface OrderDetailAddress {
  line1: string;
  line2?: string;
  city: string;
  state: string;
  postalCode: string;
}

export interface OrderDetailTiming {
  orderedAt: string;
  acceptedAt?: string | null;
  preparedAt?: string | null;
  pickedUpAt?: string | null;
  deliveredAt?: string | null;
  // Home-tiffin scheduling (#709): the customer's requested time and the chef's
  // confirmed/proposed time + status, shown to the chef at accept + in detail.
  requestedFulfillmentAt?: string | null;
  confirmedFulfillmentAt?: string | null;
  fulfillmentTimeStatus?:
    | "requested"
    | "confirmed"
    | "proposed"
    | "declined"
    | null;
}

/** One statutory tax row, split and labelled by the API (models/pricing.go). The
 *  chef sees the same rows the customer's receipt carries. */
export interface OrderDetailTaxLine {
  code: "cgst" | "sgst" | "igst" | "tax";
  label: string;
  rate: number;
  amount: number;
}

// ChefPayout lives in lib/ — the list cards and the dashboard queue render it
// too, so it can't belong to the detail hook. Re-exported for existing callers.
export type { ChefPayout } from "../lib/chefPayout";

export interface OrderDetailPricing {
  subtotal: number;
  deliveryFee: number;
  // The chef's chosen delivery fee at accept (#703); null = charged as-is.
  deliveryFeeFinal?: number | null;
  platformFee: number;
  tax: number;
  taxLines: OrderDetailTaxLine[];
  /** Paise reconciling the rows to total on an order priced before rounding. */
  rounding: number;
  chefTip: number;
  total: number;
}

export type OrderDetailStatus =
  | "pending"
  | "accepted"
  | "preparing"
  | "ready"
  | "picked_up"
  | "delivered"
  | "cancelled"
  | "rejected";

// How the order reaches the customer (backend OrderResponse.fulfillmentType).
// 'pickup' → customer collects from the chef; the chef confirms handover.
export type FulfillmentType = "delivery" | "chef_delivery" | "pickup";

type StripeReceipt =
  | { status: "confirmed"; gross: number; fee: number; net: number }
  | { status: "pending"; gross: number }
  | { status: "unavailable" };

export interface OrderDetail {
  currency: string;
  id: string;
  orderNumber: string;
  status: OrderDetailStatus;
  fulfillmentType: FulfillmentType;
  customerName: string;
  customerPhone?: string;
  items: OrderDetailItem[];
  deliveryAddress: OrderDetailAddress | string;
  specialInstructions?: string;
  deliveryInstructions?: string;
  timing: OrderDetailTiming;
  pricing: OrderDetailPricing;
  /** What the CHEF is paid: food + delivery (only when they carried it) + tip −
   *  penalty. Served from one persisted row the admin view reads too — never
   *  recomputed here. Absent until the order is delivered. */
  chefPayout?: ChefPayout;
  stripeReceipt?: StripeReceipt;
  // Authoritative self-delivery CAPABILITY (the chef's "I deliver myself"
  // toggle). The Mark-Ready carrier choice is gated on THIS — not on the
  // distance fields below, which are 0 when the chef set no radius / coords are
  // missing and so can't distinguish "can't self-deliver" from "no radius set".
  offersSelfDelivery: boolean;
  // Chef self-delivery distance gate (chef_delivery only). distanceKm is the
  // chef→drop straight-line distance; maxDistanceKm is the chef's configured
  // comfort radius. The screen shows a soft "beyond your range" warning when
  // distanceKm > maxDistanceKm > 0. Both 0 for other modes / unknown coords.
  selfDeliveryDistanceKm: number;
  selfDeliveryMaxDistanceKm: number;
  // Server-computed: whether a 3PL provider is live, i.e. whether "hand to a
  // rider" is a real option. The Mark-Ready rider button (and the mid-ready
  // switch-to-rider link) are hidden when this is false, so the chef is never
  // offered a rider while 3PL is dark.
  riderDispatchAvailable: boolean;
  // Server-computed: an open delivery-failure review is in flight (#393). The
  // chef reported "couldn't deliver"; an admin hasn't confirmed fault yet. The
  // footer closes the order off (no actions) and shows an "under review" caption.
  deliveryFailureReported: boolean;
  // Set while the customer has asked to cancel and this chef hasn't answered
  // (#475). Null otherwise. The screen banners it and disables the stage-advance
  // button; the API refuses the transition on the same condition.
  cancellationRequested: PendingCancellation | null;
}

/** A cancellation awaiting the chef's decision — the chef-facing subset. */
export interface PendingCancellation {
  id: string;
  reason?: string;
  requestedAt: string;
  respondBy?: string | null;
}

// ---- Hook --------------------------------------------------------------------

// Backend ships a FLAT ChefOrderDetailResponse (timing + pricing inline at
// the top level, items with `price`/`subtotal` field names). The screen
// consumes the nested shape above. Adapt in the queryFn so the screen
// stays untouched.
interface RawOrderItemResponse {
  id: string;
  name: string;
  quantity: number;
  price: number;
  subtotal: number;
  isVeg?: boolean;
  specialInstructions?: string;
  notes?: string;
  isCancelled?: boolean;
  cancelledReason?: string;
  cancelledAt?: string | null;
  refundAmount?: number;
}

interface RawChefOrderDetailResponse {
  currency?: string;
  chefPayout?: ChefPayout;
  stripeReceipt?: StripeReceipt;
  id: string;
  orderNumber: string;
  status: OrderDetailStatus;
  fulfillmentType?: FulfillmentType;
  customerName?: string;
  customerPhone?: string;
  items?: RawOrderItemResponse[];
  deliveryAddress?: OrderDetailAddress | string;
  specialInstructions?: string;
  deliveryInstructions?: string;
  // Flat timing
  createdAt: string;
  acceptedAt?: string | null;
  preparedAt?: string | null;
  pickedUpAt?: string | null;
  deliveredAt?: string | null;
  requestedFulfillmentAt?: string | null;
  confirmedFulfillmentAt?: string | null;
  fulfillmentTimeStatus?: OrderDetailTiming["fulfillmentTimeStatus"];
  // Flat pricing
  subtotal?: number;
  deliveryFee?: number;
  deliveryFeeFinal?: number | null;
  platformFee?: number;
  tax?: number;
  taxLines?: OrderDetailTaxLine[];
  rounding?: number;
  chefTip?: number;
  total?: number;
  // Self-delivery capability + distance gate
  offersSelfDelivery?: boolean;
  selfDeliveryDistanceKm?: number;
  selfDeliveryMaxDistanceKm?: number;
  riderDispatchAvailable?: boolean;
  deliveryFailureReported?: boolean;
  cancellationRequested?: PendingCancellation | null;
}

function adaptOrderDetail(raw: RawChefOrderDetailResponse): OrderDetail {
  return {
    id: raw.id,
    currency: raw.currency ?? raw.chefPayout?.currency ?? "INR",
    orderNumber: raw.orderNumber,
    status: raw.status,
    // Legacy orders predate the field — default to delivery (3PL).
    fulfillmentType: raw.fulfillmentType ?? "delivery",
    customerName: raw.customerName ?? "",
    customerPhone: raw.customerPhone,
    items: (raw.items ?? []).map((i) => ({
      id: i.id,
      name: i.name,
      quantity: i.quantity,
      unitPrice: i.price,
      lineTotal: i.subtotal,
      isVeg: i.isVeg,
      specialInstructions: i.specialInstructions || i.notes,
      isCancelled: i.isCancelled,
      cancelledReason: i.cancelledReason,
      cancelledAt: i.cancelledAt,
      refundAmount: i.refundAmount,
    })),
    deliveryAddress: raw.deliveryAddress ?? "",
    specialInstructions: raw.specialInstructions,
    deliveryInstructions: raw.deliveryInstructions,
    timing: {
      orderedAt: raw.createdAt,
      acceptedAt: raw.acceptedAt ?? null,
      preparedAt: raw.preparedAt ?? null,
      pickedUpAt: raw.pickedUpAt ?? null,
      deliveredAt: raw.deliveredAt ?? null,
      requestedFulfillmentAt: raw.requestedFulfillmentAt ?? null,
      confirmedFulfillmentAt: raw.confirmedFulfillmentAt ?? null,
      fulfillmentTimeStatus: raw.fulfillmentTimeStatus ?? null,
    },
    stripeReceipt: raw.stripeReceipt,
    chefPayout: raw.chefPayout ?? undefined,
    pricing: {
      subtotal: raw.subtotal ?? 0,
      deliveryFee: raw.deliveryFee ?? 0,
      deliveryFeeFinal: raw.deliveryFeeFinal ?? null,
      platformFee: raw.platformFee ?? 0,
      tax: raw.tax ?? 0,
      taxLines: raw.taxLines ?? [],
      rounding: raw.rounding ?? 0,
      chefTip: raw.chefTip ?? 0,
      total: raw.total ?? 0,
    },
    offersSelfDelivery: raw.offersSelfDelivery ?? false,
    selfDeliveryDistanceKm: raw.selfDeliveryDistanceKm ?? 0,
    selfDeliveryMaxDistanceKm: raw.selfDeliveryMaxDistanceKm ?? 0,
    riderDispatchAvailable: raw.riderDispatchAvailable ?? false,
    deliveryFailureReported: raw.deliveryFailureReported ?? false,
    cancellationRequested: raw.cancellationRequested ?? null,
  };
}

/**
 * Fetch a single order by ID from the dedicated endpoint.
 * The backend ships GET /chef/orders/:orderId with full detail.
 */
export function useOrderDetail(orderId: string | null | undefined) {
  return useQuery<OrderDetail>({
    queryKey: ["chef", "orders", "detail-v2", orderId],
    enabled: !!orderId,
    queryFn: () => {
      if (!orderId) throw new Error("orderId required");
      return api
        .get<RawChefOrderDetailResponse>(`/chef/orders/${orderId}`)
        .then((r) => adaptOrderDetail(r.data));
    },
    refetchInterval: (query) =>
      query.state.data?.stripeReceipt?.status === "pending" && query.state.dataUpdateCount < 6
        ? 10_000
        : false,
    staleTime: 15_000,
  });
}
