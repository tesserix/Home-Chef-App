import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { refundPending } from '../lib/refund-destination';
import { api } from '../lib/api';

// Customer cancellation-with-arbitration (#475/#478). Requests a cancel, shows
// the vendor's decision + refund, and disputes it. Consumes the same API the
// vendor surfaces do.

export interface CancellationRequest {
  id: string;
  orderId: string;
  status: string; // pending_vendor | auto_refunded | approved | disputed | admin_review | resolved
  vendorReason?: string;
  refundDestination?: string;
  refundTotalPaise: number;
  refundExecuted: boolean;
  vendorRespondBy?: string | null;
  /** How the un-refunded remainder divides. `vendorKeptPaise` is the chef's
   *  compensation for food already bought or cooked — per epic #475, "the
   *  withheld % becomes the vendor's payout". `platformKeptPaise` is the
   *  non-refundable platform fee plus its share of tax.
   *
   *  These are separate because collapsing them into one "Retained (fees +
   *  cancellation charge)" line told the customer the platform had taken
   *  ₹352.77 in fees when ₹320.00 of it was the chef's (#945). */
  vendorKeptPaise?: number;
  platformKeptPaise?: number;
  /** The refund snapshot's components (paise), as computed by the tier model
   *  (`services/cancellation_refund.go`). The server has always sent these; the
   *  app ignored them and called the whole non-vendor remainder "Platform fee",
   *  so withheld GST was presented to the customer as a platform charge (#1048,
   *  #1033) — beside the Dispute button, and contradicting the platform-fee line
   *  in the same block. With these, every retained rupee can be named. */
  foodRefundPaise?: number;
  deliveryRefundPaise?: number;
  taxRefundPaise?: number;
}

// Where a refund landed, as reported by the server. NOT a customer choice: the
// server derives it from the order's payment (resolveRefundDestination) and
// refunds to the original method. 'wallet' now only appears on legacy rows, or
// on an order with no gateway payment to refund against.
export type RefundDestination = 'wallet' | 'original';

/** The cancellation request for an order (null when none). Polls while pending. */
export function useCancellationRequest(orderId: string | undefined) {
  return useQuery<CancellationRequest | null>({
    queryKey: ['order', orderId, 'cancel-request'],
    queryFn: () =>
      api
        .get<{ request: CancellationRequest }>(`/v1/orders/${orderId}/cancel-request`)
        .then((r) => r.data.request)
        .catch(() => null), // 404 = no request
    enabled: Boolean(orderId),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.status === 'pending_vendor' || refundPending(query.state.data) ? 20000 : false,
  });
}

export function useRequestCancellation() {
  const qc = useQueryClient();
  return useMutation({
    // No refundDestination: the server decides (original payment method).
    mutationFn: (vars: { orderId: string; reason?: string }) =>
      api
        .post(`/v1/orders/${vars.orderId}/cancel-request`, { reason: vars.reason })
        .then((r) => r.data),
    onSettled: (_d, _error, vars) => {
      qc.invalidateQueries({ queryKey: ['order', vars.orderId] });
      qc.invalidateQueries({ queryKey: ['orders'] });
    },
  });
}

export function useDisputeCancellation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (vars: { orderId: string; reason?: string }) =>
      api
        .post(`/v1/orders/${vars.orderId}/cancel-request/dispute`, { reason: vars.reason })
        .then((r) => r.data),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ['order', vars.orderId, 'cancel-request'] }),
  });
}

/** Whether an order is at a stage the customer can still ask to cancel. */
export function orderCancellable(status: string, paymentStatus?: string): boolean {
  return paymentStatus === 'completed' && ['pending', 'accepted', 'preparing'].includes(status);
}
