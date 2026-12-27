import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useRef, useEffect, useState } from "react";
import * as Haptics from "expo-haptics";
import { multipartConfig } from "@homechef/mobile-shared/api";
import { api } from "../lib/api";
import type { ChefPayout } from "../lib/chefPayout";
import type { DashboardData, RecentOrder } from "./useVendorDashboard";
import type { OrderDetail } from "./useOrderDetail";

/** Lifecycle photo kinds the chef attaches to an order. */
export type OrderPhotoKind = "ready" | "handover";

// Uploads a required lifecycle photo (food-ready or proof-of-handover) for an
// order. Returns the public URL. The order-detail screen calls this BEFORE the
// matching status mutation, so a failed upload leaves the order in its current
// state (the chef just retries) rather than advancing without a photo.
export function useUploadOrderPhoto() {
  return useMutation({
    mutationFn: async (vars: {
      orderId: string;
      kind: OrderPhotoKind;
      uri: string;
    }) => {
      const formData = new FormData();
      const filename = vars.uri.split("/").pop() ?? `${vars.kind}.jpg`;
      // Label by the real extension. Defaulting everything non-PNG to JPEG sent
      // HEIC bytes as image/jpeg, which the API rejects outright (#photo-upload).
      const ext = filename.toLowerCase().split(".").pop() ?? "";
      const type =
        ext === "png"
          ? "image/png"
          : ext === "webp"
            ? "image/webp"
            : ext === "heic" || ext === "heif"
              ? `image/${ext}`
              : "image/jpeg";
      formData.append("file", {
        uri: vars.uri,
        name: filename,
        type,
      } as unknown as Blob);
      formData.append("kind", vars.kind);
      const res = await api.post<{ kind: OrderPhotoKind; url: string }>(
        `/chef/orders/${vars.orderId}/photos`,
        formData,
        multipartConfig(),
      );
      return res.data;
    },
  });
}

export interface OrderItem {
  name: string;
  quantity: number;
  price: number;
  subtotal?: number;
  notes?: string;
}

/** Where an order originated, tagged by the API (#435) so the vendor feed can
 *  group à-la-carte, weekly meal-plan days, subscription days, and group orders.
 *  Absent on legacy payloads → treated as à-la-carte. */
export type OrderSource = "alacarte" | "meal_plan" | "subscription" | "group";

export interface Order {
  currency?: string;
  id: string;
  customerName: string;
  items: OrderItem[];
  /** The CUSTOMER's bill. Never shown to the chef — render `chefPayout` instead
   *  (via chefPayoutAmount, which falls back to this on an older API). */
  total: number;
  /** What the CHEF is paid for this order: food + delivery (only when they
   *  carried it) + tip − penalty. Served on every chef-facing row, `estimated`
   *  until the order is delivered and the row is frozen. */
  chefPayout?: ChefPayout;
  hasStripeReceipt?: boolean;
  status:
    | "pending"
    | "accepted"
    | "rejected"
    | "preparing"
    | "ready"
    | "picked_up"
    | "delivered"
    | "cancelled";
  /** Order origin for the unified feed badge (#435). */
  source?: OrderSource;
  // How the order reaches the customer. 'pickup' → customer collects; the chef
  // confirms handover (ready → delivered). Legacy orders default to delivery.
  fulfillmentType?: "delivery" | "chef_delivery" | "pickup";
  // True while an OPEN delivery-failure review is in flight (#393): the chef
  // reported "couldn't deliver" and an admin hasn't ruled on the money yet. The
  // status stays picked_up, so the app treats the order as History (out of the
  // chef's hands) rather than leaving it in the live queue.
  deliveryFailureReported?: boolean;
  createdAt: string;
  deliveryAddress: string;
  specialInstructions?: string;
  // Optional pricing breakdown — only present on the detail/list ToResponse
  // payload. Hero card + history row don't need these, but the detail screen
  // surfaces them in the totals block.
  subtotal?: number;
  deliveryFee?: number;
  platformFee?: number;
  tax?: number;
  taxName?: string;
  tip?: number;
  discount?: number;
}

export interface OrdersResponse {
  orders: Order[];
  total: number;
  page: number;
  limit: number;
}

const UNDO_DELAY_MS = 3000;

// Order IDs the chef has optimistically accepted/rejected but whose server
// mutation may still be in its undo window. The pending query filters these out
// so a 10s background poll can't resurrect a card the chef already swiped away
// (the order is still `pending` on the server until the deferred PUT lands).
const actionedOrderIds = new Set<string>();

// Pending orders with 10s polling + new-order haptic detection
export function useVendorPendingOrders() {
  const previousCountRef = useRef(0);

  const query = useQuery<OrdersResponse>({
    queryKey: ["chef", "orders", "pending"],
    queryFn: () =>
      api
        .get<OrdersResponse>("/chef/orders?status=pending&page=1")
        .then((r) => r.data),
    refetchInterval: 10_000,
    refetchIntervalInBackground: false,
    // Hide orders that are mid-action so a background refetch can't re-add them.
    select: (data) => ({
      ...data,
      orders: data.orders.filter((o) => !actionedOrderIds.has(o.id)),
    }),
  });

  useEffect(() => {
    const count = query.data?.orders?.length ?? 0;
    if (count > previousCountRef.current) {
      Haptics.notificationAsync(Haptics.NotificationFeedbackType.Warning);
    }
    previousCountRef.current = count;
  }, [query.data]);

  return query;
}

// Order history (paginated)
export function useVendorOrderHistory(page = 1) {
  return useQuery<OrdersResponse>({
    queryKey: ["chef", "orders", "history", page],
    queryFn: () =>
      api.get<OrdersResponse>(`/chef/orders?page=${page}`).then((r) => r.data),
    staleTime: 30_000,
  });
}

export interface PendingUndo {
  orderId: string;
  action: "accepted" | "rejected";
}

// Accept/Reject with optimistic update + undo timer
export function useOrderAction() {
  const queryClient = useQueryClient();
  const [pendingUndo, setPendingUndo] = useState<PendingUndo | null>(null);
  // Timers are keyed BY ORDER (#695). A single shared timerRef meant accepting a
  // second order within the 3s undo window ran clearTimeout on the FIRST order's
  // deferred PUT — so that accept never reached the server. Trivial during a rush:
  // the cards are stacked and the accept button is 52px tall.
  //
  // Worse, the dropped mutation never reached onSettled, so its id was never
  // removed from the module-level `actionedOrderIds` — the pending query kept
  // filtering it out for the rest of the session. The chef saw it "In Progress"
  // and cooked it; the server still had it `pending` and the customer saw an
  // unaccepted order.
  const timersRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(
    new Map(),
  );
  // Which orders the chef has already actioned and not undone. REACTIVE, unlike
  // the module-level `actionedOrderIds` set the pending-list filter uses — the
  // order-detail footer has to re-render the instant Accept is tapped.
  //
  // Without it the footer stayed live for the whole 3s undo window (the mutation
  // hasn't started, so `mutation.isPending` is still false and the order is still
  // `pending` on the server), which reads as a dead button. Tapping again then
  // re-entered triggerAction and RESET the timer — so an impatient double-tap
  // pushed the accept further away, the opposite of what the chef intended.
  const [actioningIds, setActioningIds] = useState<ReadonlySet<string>>(
    new Set(),
  );
  const releaseActioning = (orderId: string) =>
    setActioningIds((cur) => {
      if (!cur.has(orderId)) return cur;
      const next = new Set(cur);
      next.delete(orderId);
      return next;
    });

  const mutation = useMutation({
    mutationFn: ({
      orderId,
      action,
      reason,
      confirmedFulfillmentAt,
    }: {
      orderId: string;
      action: "accepted" | "rejected";
      reason?: string;
      // Home-tiffin scheduling (#709): at accept, the chef confirms the customer's
      // requested time or proposes a different one (ISO). Absent = confirm as-is.
      confirmedFulfillmentAt?: string;
    }) =>
      api.put(`/chef/orders/${orderId}/status`, {
        status: action,
        reason,
        confirmedFulfillmentAt,
      }),
    onMutate: async ({ orderId }) => {
      await queryClient.cancelQueries({
        queryKey: ["chef", "orders", "pending"],
      });
      const previous = queryClient.getQueryData<OrdersResponse>([
        "chef",
        "orders",
        "pending",
      ]);
      queryClient.setQueryData<OrdersResponse>(
        ["chef", "orders", "pending"],
        (old) => {
          if (!old) return old;
          return {
            ...old,
            orders: old.orders.filter((o) => o.id !== orderId),
          };
        },
      );
      return { previous };
    },
    onError: (_err, vars, context) => {
      // Action failed — let the order resurface so the chef can retry, and drop
      // the optimistic "In Progress" entry we may have added on accept.
      actionedOrderIds.delete(vars.orderId);
      releaseActioning(vars.orderId);
      if (context?.previous) {
        queryClient.setQueryData(
          ["chef", "orders", "pending"],
          context.previous,
        );
      }
      queryClient.setQueryData<DashboardData>(["chef", "dashboard"], (old) =>
        old
          ? {
              ...old,
              recentOrders: old.recentOrders.filter(
                (o) => o.id !== vars.orderId,
              ),
              activeOrders: old.activeOrders?.filter(
                (o) => o.id !== vars.orderId,
              ),
            }
          : old,
      );
    },
    onSettled: (_data, _err, vars) => {
      actionedOrderIds.delete(vars.orderId);
      // Released only now: the refetch below carries the server's own status, so
      // the footer moves straight from "Accepting…" to the real next stage
      // instead of flashing Accept again in between.
      releaseActioning(vars.orderId);
      // Refresh the order lists AND the dashboard stats (pending count, today's
      // totals) — the dashboard was previously left stale after accept/reject.
      queryClient.invalidateQueries({ queryKey: ["chef", "orders"] });
      queryClient.invalidateQueries({ queryKey: ["chef", "dashboard"] });
    },
  });

  function triggerAction(
    orderId: string,
    action: "accepted" | "rejected",
    reason?: string,
    // Home-tiffin scheduling (#709): a proposed/confirmed fulfilment time (ISO)
    // the chef sets when accepting. Absent = confirm the customer's request as-is.
    confirmedFulfillmentAt?: string,
  ) {
    // A repeat tap on an order already actioned is a NO-OP, not a re-arm. The
    // old code cleared and re-set this order's timer, so every impatient tap
    // during the 3s window delayed the accept by another 3s — hold the button
    // down and the order is never accepted at all. Undo clears the timer, so a
    // genuine re-accept after an undo still passes this guard.
    if (timersRef.current.has(orderId)) return;

    // Haptic feedback on decisive order action (accept or reject)
    void Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium);

    // Mark actioned so background polls can't resurrect the card during the
    // undo window, then optimistically remove it and schedule the API call.
    actionedOrderIds.add(orderId);
    setActioningIds((cur) => new Set(cur).add(orderId));
    // Grab the order before removing it — for an accept we move it straight
    // into the dashboard "In Progress" list so it doesn't vanish during the
    // undo window and then pop back a few seconds later (the flicker).
    const pending = queryClient.getQueryData<OrdersResponse>([
      "chef",
      "orders",
      "pending",
    ]);
    const accepted = pending?.orders.find((o) => o.id === orderId);
    queryClient.setQueryData<OrdersResponse>(
      ["chef", "orders", "pending"],
      (old) => {
        if (!old) return old;
        return {
          ...old,
          orders: old.orders.filter((o) => o.id !== orderId),
        };
      },
    );
    if (action === "accepted" && accepted) {
      queryClient.setQueryData<DashboardData>(["chef", "dashboard"], (old) => {
        if (!old) return old;
        const optimistic: RecentOrder = {
          id: accepted.id,
          customerName: accepted.customerName,
          total: accepted.total,
          // Carry the payout across the optimistic hand-off or the card would
          // fall back to the customer total for the whole undo window.
          chefPayout: accepted.chefPayout,
          status: "accepted",
          createdAt: accepted.createdAt,
          fulfillmentType: accepted.fulfillmentType,
        };
        // The card must land wherever the dashboard READS from, or accepting makes
        // it vanish for the whole undo window — the very bug this optimistic
        // insert exists to prevent. The dashboard now prefers `activeOrders`
        // (#695), so seed that when the API provides it and fall back to
        // `recentOrders` for an app running against an older API.
        //
        // activeOrders is oldest-first (the kitchen queue), so a freshly accepted
        // order belongs at the END — it is the newest work, not the most urgent.
        if (old.activeOrders) {
          if (old.activeOrders.some((o) => o.id === orderId)) return old;
          return { ...old, activeOrders: [...old.activeOrders, optimistic] };
        }
        if (old.recentOrders.some((o) => o.id === orderId)) return old;
        return { ...old, recentOrders: [optimistic, ...old.recentOrders] };
      });
    }
    // The snackbar still shows only the most recent action — undo is a
    // single-slot affordance and stacking them would be worse UX. But every
    // order now owns its own timer, so an earlier accept still fires.
    setPendingUndo({ orderId, action });
    const existing = timersRef.current.get(orderId);
    if (existing) clearTimeout(existing);
    timersRef.current.set(
      orderId,
      setTimeout(() => {
        timersRef.current.delete(orderId);
        mutation.mutate({ orderId, action, reason, confirmedFulfillmentAt });
        // Only clear the snackbar if it is still showing THIS order — otherwise a
        // later action's undo bar would disappear when an earlier timer fired.
        setPendingUndo((cur) => (cur?.orderId === orderId ? null : cur));
      }, UNDO_DELAY_MS),
    );
  }

  function handleUndo() {
    if (pendingUndo) {
      const undoId = pendingUndo.orderId;
      // Cancel only THIS order's deferred mutation. Clearing a shared timer used
      // to silently cancel whatever other accept happened to be in flight.
      const t = timersRef.current.get(undoId);
      if (t) clearTimeout(t);
      timersRef.current.delete(undoId);
      actionedOrderIds.delete(undoId);
      releaseActioning(undoId);
      // Pull the order back out of "In Progress" — the accept was undone.
      queryClient.setQueryData<DashboardData>(["chef", "dashboard"], (old) =>
        old
          ? {
              ...old,
              recentOrders: old.recentOrders.filter((o) => o.id !== undoId),
              activeOrders: old.activeOrders?.filter((o) => o.id !== undoId),
            }
          : old,
      );
    }
    queryClient.invalidateQueries({ queryKey: ["chef", "orders", "pending"] });
    queryClient.invalidateQueries({ queryKey: ["chef", "dashboard"] });
    setPendingUndo(null);
  }

  return {
    triggerAction,
    handleUndo,
    pendingUndo,
    isLoading: mutation.isPending,
    // True from the tap until the server has answered — including the undo
    // window, which `isLoading` cannot see. Screens gate their accept/reject
    // buttons on this so the tap lands visibly and cannot be repeated.
    isActioning: (orderId: string) => actioningIds.has(orderId),
  };
}

// Generic status mutation used by the order detail screen and Dashboard "In
// Progress" section for the in-flight
// transitions (accepted → preparing → ready). Unlike useOrderAction these
// transitions don't get an undo timer — the chef wouldn't expect to "undo
// marking ready" after the fact. Optimistic update on the detail cache so
// the footer flips immediately.
export function useUpdateOrderStatus() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      orderId,
      status,
      carrier,
    }: {
      orderId: string;
      status: Order["status"];
      // Optional carrier choice the chef makes at Mark Ready (self-delivery
      // chefs only): 'chef_delivery' = I'll deliver, 'delivery' = hand to a rider.
      carrier?: "chef_delivery" | "delivery";
    }) => api.put(`/chef/orders/${orderId}/status`, { status, carrier }),
    onMutate: async ({ orderId, status }) => {
      // The screen that shows this footer reads ['chef','orders','detail-v2',id]
      // (useOrderDetail). This optimistic write addressed the older 'detail' key,
      // so it updated a cache nobody rendered and the footer sat on the old stage
      // until the refetch landed — the transition felt seconds slow for no reason.
      const detailKey = ["chef", "orders", "detail-v2", orderId];
      await queryClient.cancelQueries({ queryKey: detailKey });
      const previous = queryClient.getQueryData<OrderDetail>(detailKey);
      if (previous) {
        queryClient.setQueryData<OrderDetail>(detailKey, {
          ...previous,
          status,
        });
      }
      return { previous, detailKey };
    },
    onError: (_err, _vars, context) => {
      if (context?.previous) {
        queryClient.setQueryData(context.detailKey, context.previous);
      }
    },
    onSettled: () => {
      // Refresh dashboard + queue + history so card moves between tabs
      queryClient.invalidateQueries({ queryKey: ["chef", "orders"] });
      queryClient.invalidateQueries({ queryKey: ["chef", "dashboard"] });
    },
  });
}

// Lookup an order by id. Cache-first across the pending + history page
// caches, falling back to a targeted fetch when the detail is opened from
// a deep link (push notification). The detail screen consumes this hook.
//
// NOTE: backend has no GET /chef/orders/:orderId endpoint yet, so we can't
// refetch the single order directly — we paginate the lists. Acceptable for
// Sprint 1 because the only deep-link entry today is push notifications,
// and those always represent a pending order (cache hit guaranteed within
// the 10s polling window).
export function useVendorOrderDetail(orderId: string | null | undefined) {
  const queryClient = useQueryClient();

  return useQuery<Order>({
    queryKey: ["chef", "orders", "detail", orderId],
    enabled: !!orderId,
    queryFn: async () => {
      if (!orderId) throw new Error("orderId required");

      // 1. Peek pending cache.
      const pending = queryClient.getQueryData<OrdersResponse>([
        "chef",
        "orders",
        "pending",
      ]);
      const hitPending = pending?.orders.find((o) => o.id === orderId);
      if (hitPending) return hitPending;

      // 2. Peek any history page cache.
      const historyEntries = queryClient.getQueriesData<OrdersResponse>({
        queryKey: ["chef", "orders", "history"],
      });
      for (const [, data] of historyEntries) {
        const hit = data?.orders.find((o) => o.id === orderId);
        if (hit) return hit;
      }

      // 3. Refetch pending. Covers the push-notification deep-link case
      // where the cache was cold (app launched from a kill state).
      const freshPending = await api
        .get<OrdersResponse>("/chef/orders?status=pending&page=1")
        .then((r) => r.data);
      const hitFreshPending = freshPending.orders.find((o) => o.id === orderId);
      queryClient.setQueryData(["chef", "orders", "pending"], freshPending);
      if (hitFreshPending) return hitFreshPending;

      // 4. Refetch the first page of history. Covers a chef opening their
      // most recent completed order from history.
      const freshHistory = await api
        .get<OrdersResponse>("/chef/orders?page=1")
        .then((r) => r.data);
      const hitFreshHistory = freshHistory.orders.find((o) => o.id === orderId);
      if (hitFreshHistory) return hitFreshHistory;

      throw new Error("Order not found in cache or recent history");
    },
    staleTime: 5_000,
  });
}
