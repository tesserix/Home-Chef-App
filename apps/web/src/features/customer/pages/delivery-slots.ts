// Scheduled delivery slots (#51) — mirrors the API GET /chefs/:id/delivery-slots
// response (services.SlotAvailability).
interface DeliverySlot {
  date: string;
  slot: "lunch" | "dinner";
  label: string;
  window: string; // "12:00–14:00"
  cutoff?: string;
  remaining: number | null; // null = unlimited
  available: boolean;
  scheduledFor: string; // the slot's instant, used to gate bakery lead time
}
export interface DeliverySlotsResponse {
  slotsEnabled: boolean;
  slots: DeliverySlot[];
}
