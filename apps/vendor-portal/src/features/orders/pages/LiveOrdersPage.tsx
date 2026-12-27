import { kitchenMoney, useKitchenCurrency } from '@/shared/hooks/useKitchenMoney';
import { StripeReceipt } from '../components/StripeReceipt';
import { useState } from 'react';
import { Link } from 'react-router';
import { motion } from 'framer-motion';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { formatDistanceToNow } from 'date-fns';
import {
  Clock,
  CheckCircle2,
  XCircle,
  History,
  RefreshCw,
  Inbox,
  AlertTriangle,
} from 'lucide-react';
import { toast } from 'sonner';
import { apiClient } from '@/shared/services/api-client';
import { Button } from '@/shared/components/ui/Button';
import { Card } from '@/shared/components/ui/Card';
import { OrderStatusBadge } from '@/shared/components/ui/Badge';
import { staggerContainer, fadeInUp } from '@/shared/utils/animations';
import { OrderMessageThread } from '@/features/orders/components/OrderMessageThread';
import { OrderActionButton } from '@/features/orders/components/OrderActionButton';
import { CarrierSwitchButton } from '@/features/orders/components/CarrierSwitchButton';
import { OrderLifecyclePhotos } from '@/features/orders/components/OrderLifecyclePhotos';
import { getChefOrderAction, isLiveChefOrder } from '@/features/orders/order-actions';
import type { Carrier } from '@/features/orders/order-actions';
import type { ChefOrdersResponse, Order, OrderStatus } from '@/shared/types';

type LiveTab = 'all' | 'pending' | 'accepted' | 'preparing' | 'ready';

// `picked_up` is included so a self-delivering chef's order stays in the live
// queue while they're en route — isLiveChefOrder drops the 3PL/pickup ones,
// which are out of the chef's hands.
const LIVE_STATUSES = 'pending,accepted,preparing,ready,picked_up';

const tabs: { key: LiveTab; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'pending', label: 'Pending' },
  { key: 'accepted', label: 'Accepted' },
  { key: 'preparing', label: 'Preparing' },
  { key: 'ready', label: 'Ready' },
];

export default function LiveOrdersPage() {
  const currency = useKitchenCurrency();
  const [activeTab, setActiveTab] = useState<LiveTab>('all');
  const queryClient = useQueryClient();

  const { data: orders = [], isLoading, isRefetching } = useQuery<Order[]>({
    queryKey: ['chef-orders', 'live'],
    // /chef/orders answers { orders, total, page, limit } — see ChefOrdersResponse.
    queryFn: () =>
      apiClient
        .get<ChefOrdersResponse>('/chef/orders', { status: LIVE_STATUSES })
        .then((r) => (r.orders ?? []).filter(isLiveChefOrder)),
    refetchInterval: 30000,
  });

  const updateStatusMutation = useMutation({
    // `carrier` re-stamps the same status with a different fulfilment route
    // (deliver-it-myself ↔ hand-to-a-rider). The API treats a same-status write
    // as an idempotent no-op, so only the carrier changes.
    mutationFn: ({
      orderId,
      status,
      carrier,
    }: {
      orderId: string;
      status: OrderStatus;
      carrier?: Carrier;
    }) => apiClient.put(`/chef/orders/${orderId}/status`, { status, ...(carrier ? { carrier } : {}) }),
    onSuccess: (_data, variables) => {
      queryClient.invalidateQueries({ queryKey: ['chef-orders'] });
      toast.success(
        variables.carrier === 'chef_delivery'
          ? "You're delivering this order — mark it out for delivery when you leave."
          : variables.carrier === 'delivery'
            ? 'Handed back to a rider.'
            : 'Order status updated'
      );
    },
    onError: (err) => {
      // Surface the API's reason (e.g. "no delivery partner is available right
      // now") — a generic failure leaves the chef with no idea what to do next.
      const message =
        (err as { error?: { message?: string } })?.error?.message ??
        (err as { message?: string })?.message;
      toast.error(message || 'Failed to update order status');
    },
  });

  const handleAccept = (orderId: string) => {
    updateStatusMutation.mutate({ orderId, status: 'accepted' });
  };

  const handleReject = (orderId: string) => {
    updateStatusMutation.mutate({ orderId, status: 'rejected' });
  };

  const handleStatusAdvance = (orderId: string, nextStatus: OrderStatus, carrier?: Carrier) => {
    updateStatusMutation.mutate({ orderId, status: nextStatus, carrier });
  };

  // Re-send the CURRENT status with the other carrier — the order stays `ready`
  // and only the fulfilment route flips. This is what rescues a delivery order
  // when no rider can be dispatched.
  const handleSwitchCarrier = (orderId: string, status: OrderStatus, carrier: Carrier) => {
    updateStatusMutation.mutate({ orderId, status, carrier });
  };

  const filteredOrders = activeTab === 'all'
    ? orders
    : orders.filter((order) => order.status === activeTab);

  const pendingCount = orders.filter((o) => o.status === 'pending').length;

  return (
    <motion.div
      variants={staggerContainer}
      initial="hidden"
      animate="visible"
      className="space-y-6"
    >
      {/* Header */}
      <motion.div variants={fadeInUp} className="flex items-center justify-between">
        <div>
          <h1 className="font-display text-2xl font-semibold text-foreground">Live Orders</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            {orders.length} active order{orders.length !== 1 ? 's' : ''}
            {pendingCount > 0 && (
              <span className="ml-2 font-medium text-warning">
                ({pendingCount} pending)
              </span>
            )}
          </p>
        </div>
        <div className="flex items-center gap-3">
          {isRefetching && (
            <RefreshCw className="h-4 w-4 animate-spin text-muted-foreground" />
          )}
          <Link to="/orders/history">
            <Button variant="outline" size="sm" leftIcon={<History className="h-4 w-4" />}>
              Order History
            </Button>
          </Link>
        </div>
      </motion.div>

      {/* Tabs */}
      <motion.div
        variants={fadeInUp}
        role="tablist"
        aria-label="Filter orders by status"
        className="flex gap-1 rounded-lg bg-secondary p-1"
      >
        {tabs.map((tab) => {
          const count = tab.key === 'all'
            ? orders.length
            : orders.filter((o) => o.status === tab.key).length;
          const isActive = activeTab === tab.key;

          return (
            <button
              key={tab.key}
              type="button"
              role="tab"
              aria-selected={isActive}
              onClick={() => setActiveTab(tab.key)}
              className={`flex-1 rounded-md px-3 py-2 text-sm font-medium transition-all duration-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 ${
                isActive
                  ? 'bg-background text-foreground shadow-sm'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              {tab.label}
              {count > 0 && (
                <span
                  aria-hidden="true"
                  className={`ml-1.5 inline-flex h-5 w-5 items-center justify-center rounded-full text-xs ${
                    isActive
                      ? 'bg-primary text-primary-foreground'
                      : 'bg-muted text-muted-foreground'
                  }`}
                >
                  {count}
                </span>
              )}
              {count > 0 && <span className="sr-only">, {count} {count === 1 ? 'order' : 'orders'}</span>}
            </button>
          );
        })}
      </motion.div>

      {/* Order Cards */}
      {isLoading ? (
        <motion.div variants={fadeInUp} className="space-y-4">
          {[1, 2, 3].map((i) => (
            <Card key={i} className="animate-pulse">
              <div className="h-6 w-32 rounded bg-muted" />
              <div className="mt-3 h-4 w-48 rounded bg-muted" />
              <div className="mt-3 h-4 w-64 rounded bg-muted" />
              <div className="mt-4 flex gap-2">
                <div className="h-9 w-24 rounded-lg bg-muted" />
                <div className="h-9 w-24 rounded-lg bg-muted" />
              </div>
            </Card>
          ))}
        </motion.div>
      ) : filteredOrders.length === 0 ? (
        <motion.div variants={fadeInUp}>
          <Card className="flex flex-col items-center justify-center py-16">
            <Inbox className="h-12 w-12 text-muted-foreground/40" />
            <h3 className="mt-4 text-lg font-semibold text-foreground">
              No {activeTab === 'all' ? '' : activeTab} orders
            </h3>
            <p className="mt-1 text-sm text-muted-foreground">
              {activeTab === 'all'
                ? 'No active orders right now. New orders will appear here automatically.'
                : `No orders with "${activeTab}" status. Check other tabs or wait for new orders.`}
            </p>
          </Card>
        </motion.div>
      ) : (
        <motion.div variants={staggerContainer} className="space-y-4">
          {filteredOrders.map((order) => {
            const formatCurrency = kitchenMoney(order.currency || currency);
            const nextAction = getChefOrderAction(order.status, order.fulfillmentType, {
              offersSelfDelivery: order.offersSelfDelivery,
              riderDispatchAvailable: order.riderDispatchAvailable,
            });
            const isOrderPending =
              updateStatusMutation.isPending &&
              updateStatusMutation.variables?.orderId === order.id;

            return (
              <motion.div key={order.id} variants={fadeInUp}>
                <Card className="space-y-4">
                  {/* Order header */}
                  <div className="flex items-start justify-between">
                    <div>
                      <div className="flex items-center gap-2">
                        <h3 className="text-base font-semibold text-foreground">
                          #{order.orderNumber}
                        </h3>
                        <OrderStatusBadge status={order.status} />
                      </div>
                      <p className="mt-0.5 text-sm text-muted-foreground">
                        Customer
                      </p>
                    </div>
                    <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                      <Clock className="h-3.5 w-3.5" />
                      {formatDistanceToNow(new Date(order.createdAt), { addSuffix: true })}
                    </div>
                  </div>

                  {/* Items */}
                  <div className="rounded-lg bg-secondary/50 p-3">
                    <div className="space-y-1.5">
                      {(order.items ?? []).map((item) => (
                        <div
                          key={item.id}
                          className="flex items-center justify-between text-sm"
                        >
                          <span className="text-foreground">
                            {item.quantity}x {item.name}
                          </span>
                          <span className="font-medium text-foreground">
                            {formatCurrency(item.subtotal ?? 0)}
                          </span>
                        </div>
                      ))}
                    </div>
                    {order.specialInstructions && (
                      <p className="mt-2 border-t border-border pt-2 text-xs italic text-muted-foreground">
                        Note: {order.specialInstructions}
                      </p>
                    )}
                  </div>

                  {/* Scheduled time — so the chef sees when it's due before accepting */}
                  {order.scheduledFor && (
                    <div className="flex items-center justify-between text-sm">
                      <span className="text-muted-foreground">Scheduled for</span>
                      <span className="font-medium text-foreground">
                        {new Date(order.scheduledFor).toLocaleString('en-IN', {
                          day: 'numeric',
                          month: 'short',
                          hour: 'numeric',
                          minute: '2-digit',
                        })}
                      </span>
                    </div>
                  )}

                  {/* Fee breakdown — the chef reviews cost + delivery fee before
                      accepting (only lines that apply are shown). */}
                  <div className="space-y-1 border-t border-border pt-3 text-sm">
                    <div className="flex items-center justify-between text-muted-foreground">
                      <span>Subtotal</span>
                      <span>{formatCurrency(order.subtotal ?? 0)}</span>
                    </div>
                    {order.platformFee > 0 && (
                      <div className="flex items-center justify-between text-muted-foreground">
                        <span>Platform fee</span>
                        <span>{formatCurrency(order.platformFee)}</span>
                      </div>
                    )}
                    {order.deliveryFee > 0 && (
                      <div className="flex items-center justify-between text-muted-foreground">
                        <span>Delivery fee</span>
                        <span>{formatCurrency(order.deliveryFee)}</span>
                      </div>
                    )}
                    {order.tax > 0 && (
                      <div className="flex items-center justify-between text-muted-foreground">
                        <span>Tax</span>
                        <span>{formatCurrency(order.tax)}</span>
                      </div>
                    )}
                    {order.discount > 0 && (
                      <div className="flex items-center justify-between text-herb">
                        <span>Discount</span>
                        <span>−{formatCurrency(order.discount)}</span>
                      </div>
                    )}
                    {order.tip > 0 && (
                      <div className="flex items-center justify-between text-muted-foreground">
                        <span>Tip</span>
                        <span>{formatCurrency(order.tip)}</span>
                      </div>
                    )}
                    <div className="flex items-center justify-between border-t border-border pt-2 text-base font-semibold text-foreground">
                      <span>Total</span>
                      <span>{formatCurrency(order.total ?? 0)}</span>
                    </div>
                  </div>

                  <StripeReceipt order={order} />

                  {/* Actions */}
                  <div className="flex gap-2">
                    {order.status === 'pending' && (
                      <>
                        <Button
                          variant="success"
                          size="sm"
                          className="flex-1"
                          leftIcon={<CheckCircle2 className="h-4 w-4" />}
                          onClick={() => handleAccept(order.id)}
                          isLoading={
                            updateStatusMutation.isPending &&
                            updateStatusMutation.variables?.orderId === order.id &&
                            updateStatusMutation.variables?.status === 'accepted'
                          }
                        >
                          Accept
                        </Button>
                        <Button
                          variant="destructive"
                          size="sm"
                          className="flex-1"
                          leftIcon={<XCircle className="h-4 w-4" />}
                          onClick={() => handleReject(order.id)}
                          isLoading={
                            updateStatusMutation.isPending &&
                            updateStatusMutation.variables?.orderId === order.id &&
                            updateStatusMutation.variables?.status === 'rejected'
                          }
                        >
                          Reject
                        </Button>
                      </>
                    )}
                    {nextAction?.kind === 'advance' && (
                      <div className="flex flex-1 flex-col gap-1.5">
                        <OrderActionButton
                          orderId={order.id}
                          action={nextAction}
                          isPending={isOrderPending}
                          onAdvance={(nextStatus, carrier) =>
                            handleStatusAdvance(order.id, nextStatus, carrier)
                          }
                        />
                        {nextAction.switchTo && (
                          <CarrierSwitchButton
                            switchTo={nextAction.switchTo}
                            disabled={isOrderPending}
                            onSwitch={(carrier) =>
                              handleSwitchCarrier(order.id, order.status, carrier)
                            }
                          />
                        )}
                      </div>
                    )}
                    {nextAction?.kind === 'waiting' && (
                      <div className="flex flex-1 flex-col gap-1.5">
                        <div
                          className={`flex items-center justify-center rounded-lg border px-3 py-2 text-sm font-medium ${
                            nextAction.switchTo?.hint
                              ? 'border-warning/30 bg-warning/5 text-warning'
                              : 'border-success/30 bg-success/5 text-success'
                          }`}
                        >
                          {nextAction.switchTo?.hint ? (
                            <AlertTriangle aria-hidden="true" className="mr-2 h-4 w-4" />
                          ) : (
                            <CheckCircle2 aria-hidden="true" className="mr-2 h-4 w-4" />
                          )}
                          {nextAction.caption}
                        </div>
                        {nextAction.switchTo && (
                          <CarrierSwitchButton
                            switchTo={nextAction.switchTo}
                            disabled={isOrderPending}
                            onSwitch={(carrier) =>
                              handleSwitchCarrier(order.id, order.status, carrier)
                            }
                          />
                        )}
                      </div>
                    )}
                  </div>

                  {/* Lifecycle photos already attached — the chef's proof the
                      food-ready / handover upload landed. */}
                  <OrderLifecyclePhotos
                    orderNumber={order.orderNumber}
                    readyPhotoUrl={order.readyPhotoUrl}
                    handoverPhotoUrl={order.handoverPhotoUrl}
                  />

                  {/* Admin-mediated customer messaging (#53). */}
                  <OrderMessageThread orderId={order.id} />
                </Card>
              </motion.div>
            );
          })}
        </motion.div>
      )}
    </motion.div>
  );
}
