import { useDeliveryQuote } from "../hooks/useDeliveryQuote";
import type { DeliverySlotsResponse } from "./delivery-slots";
import { useState } from "react";
import { formatRating } from '@/shared/utils/format-rating';
import { useParams, Link, useNavigate } from "react-router";
import { useQuery, useMutation } from "@tanstack/react-query";
import {
  Star,
  Clock,
  MapPin,
  Heart,
  Share2,
  ChefHat,
  Minus,
  Plus,
  ShoppingCart,
  Check,
  AlertCircle,
  Loader2,
  ChevronRight,
  ShieldCheck,
  Users,
  AlertTriangle,
  CakeSlice,
} from "lucide-react";
import { toast } from "sonner";
import { apiClient } from "@/shared/services/api-client";
import { useCartStore, type BakeryLineConfig } from "@/app/store/cart-store";
import { useFavoritesStore } from "@/app/store/favorites-store";
import { useAuth } from "@/app/providers/AuthProvider";
import { useFormatPrice } from "@/shared/utils/format-price";
import { findItemConflicts, type DietaryProfile } from "@/shared/utils/dietary";
import { formatDate } from "@/shared/utils/format-date";
import { Button, SimpleDialog } from "@/shared/components/ui";
import { BakeryConfigurator } from "../components/BakeryConfigurator";
import type {
  Chef,
  MenuItem,
  MenuCategory,
  Review,
  PaginatedResponse,
  SelectedModifier,
  WeeklyMenu,
  WeeklyMenuItem,
} from "@/shared/types";

export default function ChefDetailPage() {
  const { id } = useParams<{ id: string }>();
  const [selectedCategory, setSelectedCategory] = useState<string | null>(null);
  const [showReviews, setShowReviews] = useState(false);

  const { data: chef, isLoading: chefLoading } = useQuery({
    queryKey: ["chef", id],
    queryFn: () => apiClient.get<Chef>(`/chefs/${id}`),
    enabled: !!id,
  });

  const [picked, setPicked] = useState("");
  const calendar = useQuery({
    queryKey: ["delivery-slots", chef?.id],
    queryFn: () => apiClient.get<DeliverySlotsResponse>(`/chefs/${chef!.id}/delivery-slots`),
    enabled: !!chef?.id,
    staleTime: 60_000,
  });
  const slots = calendar.data?.slots ?? [];
  const dates = Array.from(new Set(slots.map(s => s.date)));
  const serviceDate = dates.includes(picked) ? picked : dates[0];
  const windows = slots.filter(s => s.date === serviceDate);
  const closed = !!serviceDate && !windows.some(s => s.available);
  const { data: menu, isLoading: menuLoading, isError: menuError } = useQuery({
    queryKey: ["chef", chef?.id, "menu", serviceDate],
    queryFn: async () => {
      const response = await apiClient.get<{ categories: MenuCategory[]; items: MenuItem[]; serviceDate?: string }>(
        `/chefs/${chef!.id}/menu` + (serviceDate ? "?date=" + encodeURIComponent(serviceDate) : ""),
      );
      if (serviceDate && response.serviceDate !== serviceDate) throw new Error("Date unavailable");
      return response;
    },
    enabled: !!chef?.id && calendar.isSuccess,
  });

  const { data: reviews } = useQuery({
    queryKey: ["chef", id, "reviews"],
    queryFn: () =>
      apiClient.get<PaginatedResponse<Review>>(`/chefs/${id}/reviews`),
    enabled: !!id && showReviews,
  });

  // Chef's published fixed weekly menu (#1) — read-only preview.
  const { data: weeklyMenu } = useQuery({
    queryKey: ["chef", id, "weekly-menu"],
    queryFn: () => apiClient.get<WeeklyMenu>(`/chefs/${id}/weekly-menu`),
  });
  // Daily tiffin subscription offer (#283) — entry shown only when offered.
  const { data: mealOffer } = useQuery({
    queryKey: ["chef", id, "meal-offer"],
    queryFn: () =>
      apiClient.get<{ available: boolean }>(`/chefs/${id}/subscription`),
    enabled: !!id,
  });

  const fp = useFormatPrice(chef?.currency);
  const cart = useCartStore();
  const cartItemCount = cart.getItemCount();
  const cartPrice = useFormatPrice(cart.chef?.currency);
  const { isAuthenticated } = useAuth();
  const navigate = useNavigate();
  const { isFavorite, toggle } = useFavoritesStore();
  const favorited = id ? isFavorite(id) : false;
  // Dietary profile (#41) — used to flag menu items that clash with the
  // customer's saved diet / allergens. Only fetched when signed in.
  const { data: dietaryProfile } = useQuery({
    queryKey: ["customer-profile", "dietary"],
    queryFn: () => apiClient.get<DietaryProfile>("/customer/profile"),
    enabled: isAuthenticated,
    staleTime: 5 * 60 * 1000,
  });
  const [groupOpen, setGroupOpen] = useState(false);

  // Group / office orders (#46) — start a shared cart from this chef, then
  // invite others to add their own items and split the bill.
  const startGroup = useMutation({
    mutationFn: (type: "office" | "personal") =>
      apiClient.post<{ groupOrder: { id: string } }>("/group-orders", {
        chefId: id,
        type,
        splitMode: "split",
      }),
    onSuccess: (resp) => {
      setGroupOpen(false);
      navigate(`/group-orders/${resp.groupOrder.id}`);
    },
    onError: () =>
      toast.error("Could not start a group order. Please try again."),
  });

  const openGroup = () => {
    if (!isAuthenticated) {
      toast.error("Please log in to start a group order");
      navigate("/login");
      return;
    }
    setGroupOpen(true);
  };

  const handleFavorite = async () => {
    if (!isAuthenticated) {
      toast.error("Please log in to save favorites");
      navigate("/login");
      return;
    }
    if (!id) return;
    const result = await toggle(id);
    if (result === "max_limit") {
      toast.error("You can save up to 7 favorite chefs. Remove one first.");
    } else if (result === "unauthorized") {
      toast.error("Please log in to save favorites");
      navigate("/login");
    } else if (result === "error") {
      toast.error("Something went wrong. Please try again.");
    }
  };

  if (chefLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <Loader2
          className="h-8 w-8 animate-spin text-herb"
          aria-hidden="true"
        />
      </div>
    );
  }

  if (!chef) {
    return (
      <div className="flex min-h-screen flex-col items-center justify-center">
        <AlertCircle className="h-16 w-16 text-ink-muted" aria-hidden="true" />
        <h2 className="mt-4 text-xl font-semibold text-ink">Chef not found</h2>
        <Button asChild variant="primary" className="mt-4">
          <Link to="/chefs">Browse Chefs</Link>
        </Button>
      </div>
    );
  }

  const categories = menu?.categories || [];
  const menuItems = (menu?.items ?? []).filter(item => !serviceDate || item.isAvailable);
  const filteredItems = selectedCategory
    ? menuItems.filter((item) => item.categoryId === selectedCategory)
    : menuItems;

  return (
    <div className="min-h-screen bg-paper">
      {/* Hero Banner */}
      <div className="relative h-64 md:h-80">
        <img
          src={chef.bannerImage || chef.profileImage}
          alt=""
          width={1600}
          height={640}
          fetchPriority="high"
          decoding="async"
          className="h-full w-full object-cover"
        />
        <div aria-hidden="true" className="absolute inset-0 scrim-bottom" />
      </div>

      {/* Chef Info */}
      <div className="container-app relative -mt-20">
        <div className="rounded-xl bg-bone p-6 shadow-1 md:p-8">
          <div className="flex flex-col gap-6 md:flex-row md:items-start">
            {/* Profile Image */}
            <img
              src={chef.profileImage}
              alt=""
              width={128}
              height={128}
              loading="lazy"
              decoding="async"
              className="h-24 w-24 rounded-xl border-4 border-bone object-cover shadow-3 md:h-32 md:w-32 shrink-0"
              onError={(e) => {
                e.currentTarget.style.display = "none";
              }}
            />

            {/* Info */}
            <div className="flex-1">
              <div className="flex flex-wrap items-start gap-4">
                <div className="flex-1">
                  <div className="flex items-center gap-2">
                    <h1 className="font-display text-2xl font-semibold text-ink md:text-3xl">
                      {chef.businessName}
                    </h1>
                    {chef.testMode && <span className="text-sm font-medium text-ink">Test kitchen</span>}
                    {chef.verified && (
                      <span className="inline-flex items-center gap-1 rounded-full bg-herb-tint px-2 py-0.5 text-xs font-medium text-herb">
                        <Check className="h-3 w-3" aria-hidden="true" />
                        Verified
                      </span>
                    )}
                    {/* One store, both shelves (#1065) — a meals kitchen that
                        also bakes says so here rather than hiding it in the menu. */}
                    {chef.sellsBakery && (
                      <Link
                        to="/bakery"
                        className="inline-flex items-center gap-1 rounded-full bg-herb-tint px-2 py-0.5 text-xs font-medium text-herb"
                      >
                        <CakeSlice className="h-3 w-3" aria-hidden="true" />
                        Bakery
                      </Link>
                    )}
                  </div>
                  <p className="mt-1 text-ink-soft">
                    {chef.cuisines.join(" • ")}
                  </p>
                  {/* FSSAI licence — surfaces statutory compliance (FSS Act §31) to customers. */}
                  {/* TODO(CW-01c): Backend must expose `fssaiLicenseNumber` on /chefs/:id. */}
                  {chef.fssaiLicenseNumber ? (
                    <div className="mt-2 flex items-center gap-2 text-xs text-ink-soft">
                      <ShieldCheck
                        className="h-4 w-4 text-herb"
                        aria-hidden="true"
                      />
                      <span>
                        FSSAI licence:{" "}
                        <span className="font-mono">
                          {chef.fssaiLicenseNumber}
                        </span>
                      </span>
                    </div>
                  ) : null}
                </div>

                {/* Actions */}
                <div className="flex gap-2">
                  <Button
                    variant="outline"
                    leftIcon={<Users aria-hidden="true" className="h-5 w-5" />}
                    onClick={openGroup}
                  >
                    Group order
                  </Button>
                  <Button
                    variant="outline"
                    size="icon"
                    onClick={handleFavorite}
                    aria-label={
                      favorited
                        ? `Remove ${chef.businessName} from favorites`
                        : `Save ${chef.businessName} to favorites`
                    }
                    aria-pressed={favorited}
                  >
                    <Heart
                      aria-hidden="true"
                      className={`h-5 w-5 transition-colors ${favorited ? "fill-paprika text-paprika" : ""}`}
                    />
                  </Button>
                  <Button variant="outline" size="icon" aria-label="Share chef">
                    <Share2 aria-hidden="true" className="h-5 w-5" />
                  </Button>
                </div>
              </div>

              <p className="mt-4 text-ink-soft">{chef.description}</p>

              {/* Stats */}
              <div className="mt-6 flex flex-wrap gap-6">
                <div className="flex items-center gap-2">
                  <div className="flex items-center gap-1 rounded-lg bg-herb-tint px-2 py-1">
                    <Star
                      className="h-4 w-4 fill-herb text-herb"
                      aria-hidden="true"
                    />
                    <span className="font-semibold text-herb tabular-nums">
                      {formatRating(chef.rating)}
                    </span>
                  </div>
                  <span className="text-sm text-ink-muted">
                    ({chef.totalReviews} reviews)
                  </span>
                </div>

                <div className="flex items-center gap-2 text-sm text-ink-soft">
                  <Clock className="h-4 w-4" aria-hidden="true" />
                  {chef.prepTime} prep time
                </div>

                <div className="flex items-center gap-2 text-sm text-ink-soft">
                  <MapPin className="h-4 w-4" aria-hidden="true" />
                  {chef.serviceRadius} km delivery radius
                </div>

                <div className="flex items-center gap-2 text-sm text-ink-soft">
                  <ChefHat className="h-4 w-4" aria-hidden="true" />
                  {chef.totalOrders}+ orders
                </div>
              </div>

              {/* Status & Fees */}
              <div className="mt-6 flex flex-wrap items-center gap-4 rounded-lg bg-paper p-4">
                <div>
                  {chef.acceptingOrders ? (
                    <span className="inline-flex items-center gap-1 text-herb">
                      <span className="h-2 w-2 rounded-full bg-herb" />
                      Open for orders
                    </span>
                  ) : (
                    <span className="inline-flex items-center gap-1 text-ink-muted">
                      <span className="h-2 w-2 rounded-full bg-ink-muted" />
                      Currently closed
                    </span>
                  )}
                </div>
                <div className="text-sm text-ink-soft">
                  Min. order:{" "}
                  <span className="font-medium">{fp(chef.minimumOrder)}</span>
                </div>
                <div className="text-sm text-ink-soft">
                  Delivery:{" "}
                  <span className="font-medium">{fp(chef.deliveryFee)}</span>
                </div>
                <div className="text-sm text-ink-soft">
                  Price range:{" "}
                  <span className="font-medium">{chef.priceRange}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      {/* Fixed weekly menu (#1) — read-only, only when the chef has published. */}
      {weeklyMenu?.isPublished && (weeklyMenu.items?.length ?? 0) > 0 && (
        <div className="container-app mt-8">
          <WeeklyMenuSection items={weeklyMenu.items} fp={fp} />
          {/* Pre-book a week. Web rendered the weekly menu read-only, so the menu
              was visible but unbookable — the whole point of publishing it. */}
          <Link
            to={`/chefs/${id}/plan-week`}
            className="mt-4 flex items-center justify-between rounded-xl border border-herb/30 bg-herb-tint px-4 py-3 text-sm font-medium text-herb hover:bg-herb-tint/80"
          >
            Plan a week of meals — pre-book tiffin from this chef
            <span aria-hidden="true">›</span>
          </Link>
          {(mealOffer as unknown as { available?: boolean } | undefined)
            ?.available && (
            <Link
              to={`/chefs/${id}/subscribe`}
              className="mt-4 flex items-center justify-between rounded-xl border border-herb/30 bg-herb-tint px-4 py-3 text-sm font-medium text-herb hover:bg-herb-tint/80"
            >
              Subscribe to a daily tiffin — recurring, delivered automatically
              <span aria-hidden="true">›</span>
            </Link>
          )}
        </div>
      )}

      {/* Menu Section */}
      <div className="container-app mt-8 pb-32">
        <div className="flex flex-col lg:flex-row lg:gap-8">
          {/* Categories Sidebar */}
          <div className="mb-6 lg:mb-0 lg:w-64 lg:flex-shrink-0">
            <div className="rounded-xl bg-bone p-4 shadow-1 lg:sticky lg:top-24">
              <h3 className="font-semibold text-ink mb-3">Categories</h3>
              <div className="flex flex-wrap gap-2 lg:flex-col lg:gap-1">
                <button
                  type="button"
                  onClick={() => setSelectedCategory(null)}
                  className={`rounded-lg px-3 py-2 text-left text-sm transition-colors ${
                    selectedCategory === null
                      ? "bg-herb-tint text-herb font-medium"
                      : "text-ink-soft hover:bg-mist"
                  }`}
                >
                  All Items ({menuItems.length})
                </button>
                {categories.map((category) => {
                  const count = menuItems.filter(
                    (i) => i.categoryId === category.id,
                  ).length;
                  return (
                    <button
                      type="button"
                      key={category.id}
                      onClick={() => setSelectedCategory(category.id)}
                      className={`rounded-lg px-3 py-2 text-left text-sm transition-colors ${
                        selectedCategory === category.id
                          ? "bg-herb-tint text-herb font-medium"
                          : "text-ink-soft hover:bg-mist"
                      }`}
                    >
                      {category.name} ({count})
                    </button>
                  );
                })}
              </div>

              {/* Reviews Link */}
              <div className="mt-6 pt-4 border-t">
                <button
                  type="button"
                  onClick={() => setShowReviews(!showReviews)}
                  className="flex items-center justify-between w-full text-left text-sm text-ink-soft hover:text-ink"
                >
                  <span>Reviews ({chef.totalReviews})</span>
                  <ChevronRight
                    className={`h-4 w-4 transition-transform ${showReviews ? "rotate-90" : ""}`}
                    aria-hidden="true"
                  />
                </button>
              </div>
            </div>
          </div>

          {/* Menu Items */}
          <div className="flex-1">
            {!showReviews && serviceDate && (
              <section className="mb-5" aria-label="Menu dates">
                <h2 className="mb-2 font-semibold">Choose a day · one order per day{chef.currency && ` · ${chef.currency}`}</h2>
                <div className="grid grid-cols-7 gap-1 sm:gap-2">
                  {dates.map(date => {
                    const day = new Date(date + "T12:00:00");
                    const open = slots.some(s => s.date === date && s.available);
                    return (
                      <button key={date} type="button" aria-pressed={date === serviceDate}
                        aria-label={day.toDateString() + (open ? "" : ", closed")}
                        onClick={() => { setPicked(date); setSelectedCategory(null); }}
                        className={`rounded-lg py-2 text-xs sm:text-sm ${date === serviceDate ? "bg-herb text-white" : open ? "bg-bone text-ink" : "bg-mist text-ink-muted"}`}>
                        {day.toLocaleDateString("en-AU", { weekday: "short" })}
                        <strong className="block">{day.getDate()}</strong>
                        {!open && <span className="block text-[10px]">Closed</span>}
                      </button>
                    );
                  })}
                </div>
                <p className="mt-3 font-medium">{new Date(serviceDate + "T12:00:00").toLocaleDateString("en-AU", { weekday: "long", day: "numeric", month: "long" })}</p>
                {windows.map(w => <p key={w.slot} className="text-sm text-ink-soft">
                  {w.label} {w.window}{!w.available ? " · Closed" : w.cutoff ? " · Order before " + w.cutoff : ""}
                </p>)}
              </section>
            )}
            {calendar.isError || menuError ? (
              <p role="alert">Couldn’t load the menu. Please try again.</p>
            ) : calendar.isLoading || menuLoading ? (
              <div className="flex items-center justify-center py-12">
                <Loader2
                  className="h-8 w-8 animate-spin text-herb"
                  aria-hidden="true"
                />
              </div>
            ) : showReviews ? (
              <ReviewsList reviews={reviews?.data || []} />
            ) : (
              <div className="space-y-4">
                {filteredItems.length === 0 ? (
                  <div className="rounded-xl bg-bone p-8 text-center shadow-1">
                    <p className="text-ink-muted">{serviceDate && !selectedCategory ? "No dishes scheduled for this day. Choose another date." : "No items in this category"}</p>
                  </div>
                ) : (
                  filteredItems.map((item) => (
                    <MenuItemCard
                      key={item.id + serviceDate}
                      item={{ ...item, serviceDate, isAvailable: item.isAvailable && !closed }}
                      chefId={chef.id}
                      profile={dietaryProfile}
                      chefInfo={{
                        id: chef.id,
                        businessName: chef.businessName,
                        profileImage: chef.profileImage,
                        deliveryFee: chef.deliveryFee,
                        minimumOrder: chef.minimumOrder,
                        currency: chef.currency,
                        testMode: chef.testMode,
                      }}
                    />
                  ))
                )}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Floating Cart Button */}
      {cartItemCount > 0 && (
        <div className="fixed bottom-6 left-4 right-4 md:left-auto md:right-6 md:w-auto z-40">
          <Button
            asChild
            variant="primary"
            size="lg"
            className="w-full justify-between gap-4 shadow-3 md:justify-center"
          >
            <Link
              to="/cart"
              aria-label={`View cart, ${cartItemCount} items, ${cartPrice(cart.getSubtotal())}`}
            >
              <div className="flex items-center gap-3">
                <ShoppingCart aria-hidden="true" className="h-5 w-5" />
                <span>View Cart</span>
              </div>
              <div className="flex items-center gap-2">
                <span className="rounded-full bg-bone/20 px-2 py-0.5 text-sm">
                  {cartItemCount} items
                </span>
                <span className="font-semibold">{cartPrice(cart.getSubtotal())}</span>
              </div>
            </Link>
          </Button>
        </div>
      )}

      {/* Group / office order chooser (#46) */}
      <SimpleDialog
        open={groupOpen}
        onOpenChange={setGroupOpen}
        size="sm"
        title="Start a group order"
        description={`Order together from ${chef.businessName}. Invite others to add their own dishes — everyone pays their own share, and it arrives in one delivery.`}
      >
        <div className="mt-2 grid gap-3">
          <button
            type="button"
            disabled={startGroup.isPending}
            onClick={() => startGroup.mutate("personal")}
            className="rounded-xl border border-mist bg-paper p-4 text-left transition-colors hover:border-herb disabled:opacity-50"
          >
            <p className="font-medium text-ink">Personal group</p>
            <p className="mt-0.5 text-sm text-ink-soft">
              Friends, family, or a casual meet-up.
            </p>
          </button>
          <button
            type="button"
            disabled={startGroup.isPending}
            onClick={() => startGroup.mutate("office")}
            className="rounded-xl border border-mist bg-paper p-4 text-left transition-colors hover:border-herb disabled:opacity-50"
          >
            <p className="font-medium text-ink">Office order</p>
            <p className="mt-0.5 text-sm text-ink-soft">
              A team lunch or corporate event.
            </p>
          </button>
        </div>
      </SimpleDialog>
    </div>
  );
}

function MenuItemCard({
  item,
  chefInfo,
  profile,
}: {
  item: MenuItem & { serviceDate?: string };
  chefId?: string;
  profile?: DietaryProfile;
  chefInfo: {
    id: string;
    businessName: string;
    profileImage?: string;
    deliveryFee: number;
    minimumOrder: number;
    currency?: string;
    testMode?: boolean;
  };
}) {
  const [quantity, setQuantity] = useState(1);
  const conflicts = profile ? findItemConflicts(profile, item) : [];
  const fp = useFormatPrice(chefInfo.currency);
  const cart = useCartStore();

  // Favorite dish (#237) — heart in the card header.
  const { isFavoriteDish, toggleDish } = useFavoritesStore();
  const dishSaved = isFavoriteDish(item.id);
  const handleToggleDish = async () => {
    const r = await toggleDish(item.id);
    if (r === "unauthorized") toast.error("Please sign in to save dishes");
    else if (r === "max_limit")
      toast.error("You've reached the maximum number of saved dishes");
    else if (r === "error") toast.error("Could not update your saved dishes");
  };

  const cartItem = cart.items.find((i) => i.menuItemId === item.id && i.serviceDate === item.serviceDate);

  // Add-ons (#232): items with modifier groups open a picker before adding.
  const hasModifiers = (item.modifierGroups?.length ?? 0) > 0;
  const [modOpen, setModOpen] = useState(false);
  const [picks, setPicks] = useState<Record<string, string[]>>({});
  // A bake is priced only once it's configured (#1065), so it can't be added
  // straight from the card — size, shape and flavour come first.
  const isBake = item.bakery != null;
  const [bakeOpen, setBakeOpen] = useState(false);
  // A cart already holding another kitchen's food blocks this add. Rather than
  // telling the customer to go and fix it themselves, hold the attempted line
  // here and offer to replace the cart — the same choice the mobile app gives.
  const [pendingLine, setPendingLine] = useState<{
    quantity: number;
    modifiers?: SelectedModifier[];
    bakery?: BakeryLineConfig;
  } | null>(null);

  const addLine = (
    modifiers?: SelectedModifier[],
    bakery?: BakeryLineConfig,
    qty = quantity,
  ) => {
    try {
      if (cart.items.length === 0 || cart.chefId === chefInfo.id) cart.setChef(chefInfo);
      cart.addItem(item, qty, undefined, modifiers, bakery);
      toast.success(`Added ${item.name} to cart`);
      setQuantity(1);
    } catch (error) {
      if (error instanceof Error && error.message === "DIFFERENT_DATE") {
        toast.error("Your cart is for another day. Check out or clear it first.");
        return;
      }
      if (error instanceof Error && error.message === "DIFFERENT_CHEF") {
        // Offer the way out instead of naming the obstacle. The previous copy
        // ("Clear cart first") described a task the customer had no control to
        // perform from this screen, so the only way forward was to guess.
        setPendingLine({ quantity: qty, modifiers, bakery });
      }
    }
  };

  // Replace the cart with this kitchen's line. Ordering matters: clear first so
  // addItem no longer sees a foreign chefId, then set the chef, then add — the
  // store derives chefId from the cart being empty.
  const replaceCartWithLine = () => {
    if (!pendingLine) return;
    cart.clearCart();
    cart.setChef(chefInfo);
    cart.addItem(
      item,
      pendingLine.quantity,
      undefined,
      pendingLine.modifiers,
      pendingLine.bakery,
    );
    toast.success(`Cart replaced with ${item.name}`);
    setQuantity(1);
    setPendingLine(null);
  };

  const handleAddToCart = () => {
    if (isBake) {
      setBakeOpen(true);
      return;
    }
    if (hasModifiers) {
      setModOpen(true);
      return;
    }
    addLine();
  };

  // Build the selection, delta + whether required groups are satisfied.
  const groups = item.modifierGroups ?? [];
  const selectedModifiers: SelectedModifier[] = [];
  let modValid = true;
  for (const g of groups) {
    const chosen = picks[g.id] ?? [];
    const minSel = g.required ? Math.max(1, g.minSelect) : g.minSelect;
    if (chosen.length < minSel) modValid = false;
    if (g.maxSelect > 0 && chosen.length > g.maxSelect) modValid = false;
    for (const oid of chosen) {
      const o = g.options.find((x) => x.id === oid);
      if (o)
        selectedModifiers.push({
          groupId: g.id,
          groupName: g.name,
          optionId: o.id,
          optionName: o.name,
          priceDelta: o.priceDelta,
        });
    }
  }
  const selectionBase = quantity * (item.price + selectedModifiers.reduce((s, m) => s + m.priceDelta, 0));
  const { data: preview, isPlaceholderData } = useDeliveryQuote(modOpen && modValid ? chefInfo.id : undefined, {
    subtotal: selectionBase, fulfillment: "pickup",
  });
  const toggleOption = (groupId: string, optionId: string, single: boolean) =>
    setPicks((prev) => {
      const cur = prev[groupId] ?? [];
      if (single)
        return { ...prev, [groupId]: cur.includes(optionId) ? [] : [optionId] };
      return {
        ...prev,
        [groupId]: cur.includes(optionId)
          ? cur.filter((id) => id !== optionId)
          : [...cur, optionId],
      };
    });

  return (
    <div className="card overflow-hidden">
      <div className="flex gap-4 p-4">
        {/* Image */}
        {item.imageUrl && (
          <div className="relative h-28 w-28 flex-shrink-0 overflow-hidden rounded-lg">
            <img
              src={item.imageUrl}
              alt=""
              width={112}
              height={112}
              loading="lazy"
              decoding="async"
              className="h-full w-full object-cover"
              onError={(e) => {
                e.currentTarget.style.display = "none";
              }}
            />
            {item.isFeatured && (
              <div className="absolute top-1 left-1 rounded bg-herb px-1.5 py-0.5 text-xs font-medium text-paper">
                Popular
              </div>
            )}
          </div>
        )}

        {/* Content */}
        <div className="flex-1 min-w-0">
          <div className="flex items-start justify-between gap-2">
            <div>
              <h3 className="font-semibold text-ink">{item.name}</h3>
              {/* Per-dish rating rolled up from reviews (#145) */}
              {item.rating != null && item.rating > 0 && (
                <div className="mt-0.5 flex items-center gap-1 text-sm">
                  <Star
                    className="h-3.5 w-3.5 fill-herb text-herb"
                    aria-hidden="true"
                  />
                  <span className="font-medium text-ink">
                    {item.rating.toFixed(1)}
                  </span>
                  {item.totalReviews ? (
                    <span className="text-ink-muted">
                      ({item.totalReviews})
                    </span>
                  ) : null}
                </div>
              )}
              <p className="mt-1 text-sm text-ink-muted line-clamp-2">
                {item.description}
              </p>
              {/* Combo includes (#233) */}
              {item.isCombo &&
                item.comboItems &&
                item.comboItems.length > 0 && (
                  <p className="mt-1 text-xs font-medium text-herb">
                    Includes:{" "}
                    {item.comboItems
                      .map((c) =>
                        c.quantity > 1 ? `${c.quantity}× ${c.name}` : c.name,
                      )
                      .join(", ")}
                  </p>
                )}
            </div>

            {/* Save/favorite heart (#237) */}
            <button
              type="button"
              onClick={handleToggleDish}
              aria-pressed={dishSaved}
              aria-label={
                dishSaved
                  ? `Remove ${item.name} from saved`
                  : `Save ${item.name}`
              }
              className="-mr-1 -mt-1 shrink-0 rounded-full p-1.5 text-ink-muted transition-colors hover:bg-mist"
            >
              <Heart
                className={`h-5 w-5 ${dishSaved ? "fill-paprika text-paprika" : ""}`}
                aria-hidden="true"
              />
            </button>
          </div>

          {/* Tags */}
          {item.dietaryTags.length > 0 && (
            <div className="mt-2 flex flex-wrap gap-1">
              {item.dietaryTags.map((tag) => (
                <span
                  key={tag}
                  className="rounded bg-herb-tint px-2 py-0.5 text-xs text-herb"
                >
                  {tag}
                </span>
              ))}
            </div>
          )}

          {/* Allergen badges (#41) — cautionary tone */}
          {item.allergens.length > 0 && (
            <div className="mt-2 flex flex-wrap gap-1">
              {item.allergens.map((a) => (
                <span
                  key={a}
                  className="rounded bg-paprika-tint px-2 py-0.5 text-xs text-paprika"
                >
                  {a}
                </span>
              ))}
            </div>
          )}

          {/* Dietary conflict warning (#41) */}
          {conflicts.length > 0 && (
            <p className="mt-2 flex items-start gap-1 text-xs font-medium text-paprika">
              <AlertTriangle
                className="mt-0.5 h-3.5 w-3.5 flex-shrink-0"
                aria-hidden="true"
              />
              <span>{conflicts.map((cf) => cf.detail).join(" · ")}</span>
            </p>
          )}

          {/* Price and Actions */}
          <div className="mt-4 flex items-center justify-between">
            <div className="flex items-baseline gap-2">
              {/* A per-kg bake has no single price until it's sized (#1065). */}
              {isBake && item.bakery!.pricePerKg > 0 ? (
                <span className="text-lg font-semibold text-ink">
                  from {fp(item.bakery!.pricePerKg * item.bakery!.minWeightKg)}
                </span>
              ) : (
                <span className="text-lg font-semibold text-ink">
                  {fp(item.customerPrice ?? item.price)}
                  {item.customerPrice != null && item.customerPrice > item.price && (
                    <span className="block text-sm font-normal text-ink-muted">
                      Includes tax and applicable fees · Base {fp(item.price)}
                    </span>
                  )}
                </span>
              )}
              {!isBake && item.comparePrice && (
                <span className="text-sm text-ink-muted line-through">
                  {fp(item.comparePrice)}
                </span>
              )}
            </div>

            {/* Capacity (#48): low-stock hint when capped and not sold out. */}
            {item.remainingToday != null &&
            item.remainingToday > 0 &&
            !item.soldOut ? (
              <p className="mb-1 text-xs text-ink-muted tabular-nums">
                {item.remainingToday} left
              </p>
            ) : null}

            {item.soldOut ? (
              <span className="text-sm font-semibold text-paprika">
                Sold out
              </span>
            ) : item.isAvailable ? (
              <div className="flex items-center gap-2">
                {/* Quantity selector — a bake picks its quantity inside the
                    configurator, alongside the size that prices it. */}
                <div
                  className={`flex items-center rounded-lg border ${isBake ? "hidden" : ""}`}
                >
                  <button
                    type="button"
                    onClick={() => setQuantity(Math.max(1, quantity - 1))}
                    className="p-2 hover:bg-mist"
                  >
                    <Minus className="h-4 w-4" aria-hidden="true" />
                  </button>
                  <span className="w-8 text-center">{quantity}</span>
                  <button
                    type="button"
                    onClick={() => setQuantity(quantity + 1)}
                    className="p-2 hover:bg-mist"
                  >
                    <Plus className="h-4 w-4" aria-hidden="true" />
                  </button>
                </div>

                <Button variant="primary" size="sm" onClick={handleAddToCart}>
                  {isBake ? "Customise" : hasModifiers ? (item.modifierGroups?.some(g => /^size$/i.test(g.name.trim())) ? "Choose size" : "Options") : cartItem ? "Add More" : "Add"}
                </Button>
              </div>
            ) : (
              <span className="text-sm text-ink-muted">Unavailable</span>
            )}
          </div>
        </div>
      </div>

      {/* Cake configurator (#1065) */}
      {isBake && (
        <BakeryConfigurator
          item={item}
          currency={chefInfo.currency}
          open={bakeOpen}
          onOpenChange={setBakeOpen}
          onConfirm={(config, summary, unitPrice, qty) => {
            setBakeOpen(false);
            addLine(
              undefined,
              {
                bakery: config,
                unitPrice,
                summary,
                leadTimeHours: item.bakery?.leadTimeHours ?? 0,
              },
              qty,
            );
          }}
        />
      )}

      {/* Add-on picker (#232) */}
      {hasModifiers && (
        <SimpleDialog
          open={modOpen}
          onOpenChange={setModOpen}
          size="md"
          title={item.name}
        >
          <div className="space-y-4">
            {groups.map((g) => {
              const single = g.maxSelect === 1;
              const chosen = picks[g.id] ?? [];
              return (
                <div key={g.id}>
                  <div className="mb-1 flex items-center justify-between">
                    <span className="font-medium text-ink">{g.name}</span>
                    <span className="text-xs text-ink-muted">
                      {g.required ? "Required" : "Optional"}
                      {g.maxSelect > 1 ? ` · up to ${g.maxSelect}` : ""}
                    </span>
                  </div>
                  <div className="space-y-1.5">
                    {g.options.map((o) => {
                      const on = chosen.includes(o.id);
                      return (
                        <button
                          key={o.id}
                          type="button"
                          aria-pressed={on}
                          disabled={!o.isAvailable}
                          onClick={() => toggleOption(g.id, o.id, single)}
                          className={`flex w-full items-center justify-between rounded-lg border px-3 py-2 text-left text-sm ${
                            on ? "border-herb bg-herb-tint" : "border-mist"
                          } ${!o.isAvailable ? "opacity-40" : ""}`}
                        >
                          <span className="text-ink">{o.name}</span>
                          <span className="text-ink-muted tabular-nums">
                            {o.priceDelta !== 0
                              ? `${o.priceDelta > 0 ? "+" : ""}${fp(o.priceDelta)}`
                              : "Included"}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            })}
            <Button
              variant="primary"
              fullWidth
              disabled={!modValid}
              onClick={() => {
                setModOpen(false);
                addLine(selectedModifiers);
                setPicks({});
              }}
            >
              Add ·{" "}
              {preview && !isPlaceholderData ? fp(preview.total) : "Base " + fp(selectionBase)}
            </Button>
            {!modValid && (
              <p className="text-center text-xs text-ink-muted">
                Choose the required options to continue
              </p>
            )}
          </div>
        </SimpleDialog>
      )}
      {/* Cross-kitchen replace. A cart holds one kitchen's food at a time —
            each order goes to one chef — so adding from a second kitchen is a
            choice between the two, not an error. Offer it as such. */}
      <SimpleDialog
        open={pendingLine !== null}
        onOpenChange={(open) => {
          if (!open) setPendingLine(null);
        }}
        size="sm"
        title="Start a new cart?"
      >
        <div className="space-y-4">
          <p className="text-sm text-ink-soft">
            Your cart has food from{" "}
            <span className="font-medium text-ink">
              {cart.chef?.businessName ?? "another kitchen"}
            </span>
            . Each order goes to one kitchen, so adding {item.name} will empty
            your current cart and start a new one.
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => setPendingLine(null)}>
              Keep my cart
            </Button>
            <Button onClick={replaceCartWithLine}>Replace cart</Button>
          </div>
        </div>
      </SimpleDialog>
    </div>
  );
}

function ReviewsList({ reviews }: { reviews: Review[] }) {
  if (reviews.length === 0) {
    return (
      <div className="rounded-xl bg-bone p-8 text-center shadow-1">
        <p className="text-ink-muted">No reviews yet</p>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <h3 className="text-xl font-semibold text-ink">Customer Reviews</h3>
      {reviews.map((review) => (
        <div key={review.id} className="card p-4">
          <div className="flex items-start gap-4">
            <div className="flex-1">
              <div className="flex items-center gap-2">
                <div className="flex items-center">
                  {[...Array(5)].map((_, i) => (
                    <Star
                      key={i}
                      className={`h-4 w-4 ${
                        i < review.overallRating
                          ? "fill-amber text-amber"
                          : "text-ink-muted"
                      }`}
                      aria-hidden="true"
                    />
                  ))}
                </div>
                <span className="text-sm text-ink-muted">
                  {formatDate(review.createdAt)}
                </span>
              </div>
              {review.title && (
                <h4 className="mt-2 font-medium text-ink">{review.title}</h4>
              )}
              {review.comment && (
                <p className="mt-2 text-ink-soft">{review.comment}</p>
              )}
              {review.chefResponse && (
                <div className="mt-3 rounded-lg bg-paper p-3">
                  <p className="text-sm font-medium text-ink-soft">
                    Chef's Response:
                  </p>
                  <p className="mt-1 text-sm text-ink-soft">
                    {review.chefResponse}
                  </p>
                </div>
              )}
            </div>
          </div>
        </div>
      ))}
    </div>
  );
}

// Read-only fixed weekly menu on chef detail (#1). Grouped by day (Mon-first),
// each cell shows a veg/non-veg dot, slot, dish, price. Presentational.
const WM_DAY_ORDER = [1, 2, 3, 4, 5, 6, 0];
const WM_SLOT_ORDER: WeeklyMenuItem["slot"][] = ["lunch", "dinner"];

const WM_DAY_SHORT = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

/**
 * The weekly tiffin menu, as day tabs rather than the full 7-day grid.
 *
 * Rendering all seven days inline pushed the à la carte menu roughly seven
 * screens down, so anyone who wanted a single dish had to scroll past a week of
 * tiffin they hadn't asked about. Showing one day at a time — today first, since
 * that's the day a browsing customer cares about — keeps the whole week
 * discoverable (every day is one click away, and the tabs prove the week is
 * covered) while giving the à la carte list back its place near the top.
 */
function WeeklyMenuSection({
  items,
  fp,
}: {
  items: WeeklyMenuItem[];
  fp: (amount: number) => string;
}) {
  const byDay = new Map<number, WeeklyMenuItem[]>();
  for (const it of items) {
    const arr = byDay.get(it.dayOfWeek) ?? [];
    arr.push(it);
    byDay.set(it.dayOfWeek, arr);
  }
  const days = WM_DAY_ORDER.filter((d) => byDay.has(d));

  // Default to today when the chef cooks today, else the first day they do.
  const todayIdx = new Date().getDay();
  const [activeDay, setActiveDay] = useState<number>(
    days.includes(todayIdx) ? todayIdx : (days[0] ?? 1),
  );
  const selected = days.includes(activeDay) ? activeDay : (days[0] ?? 1);

  const cells = (byDay.get(selected) ?? []).slice().sort((a, b) => {
    const s = WM_SLOT_ORDER.indexOf(a.slot) - WM_SLOT_ORDER.indexOf(b.slot);
    return s !== 0 ? s : a.variant.localeCompare(b.variant);
  });

  return (
    <section aria-label="This week's menu">
      <h2 className="font-display text-display-xs text-ink">
        This week&apos;s menu
      </h2>
      <p className="mt-1 text-sm text-ink-soft">
        A fixed menu — every subscriber gets the same dish each day.
      </p>

      <div
        className="mt-4 flex gap-1.5 overflow-x-auto pb-1"
        role="tablist"
        aria-label="Day of the week"
      >
        {days.map((day) => {
          const isActive = day === selected;
          return (
            <button
              key={day}
              type="button"
              role="tab"
              aria-selected={isActive}
              onClick={() => setActiveDay(day)}
              className={`shrink-0 rounded-full px-3.5 py-1.5 text-sm font-medium transition-colors ${
                isActive
                  ? "bg-ink text-paper"
                  : "border border-mist bg-paper text-ink-soft hover:text-ink"
              }`}
            >
              {WM_DAY_SHORT[day]}
              {day === todayIdx ? (
                <span className="ml-1 text-xs opacity-70">Today</span>
              ) : null}
            </button>
          );
        })}
      </div>

      <div
        className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4"
        role="tabpanel"
      >
        {cells.map((c, i) => {
          const isVeg = c.variant === "veg";
          return (
            <div
              key={c.id ?? `${selected}-${c.slot}-${c.variant}-${i}`}
              className="rounded-lg border border-mist bg-paper p-3"
            >
              <div className="flex items-center gap-1.5">
                <span
                  className={`h-2 w-2 rounded-sm ${isVeg ? "bg-herb" : "bg-paprika"}`}
                  aria-hidden="true"
                />
                <span className="text-xs font-medium text-ink-soft">
                  {c.slot === "lunch" ? "Lunch" : "Dinner"} ·{" "}
                  {isVeg ? "Veg" : "Non-veg"}
                </span>
              </div>
              <p className="mt-1 line-clamp-2 text-sm font-semibold text-ink">
                {c.name}
              </p>
              {c.price > 0 ? (
                <p className="mt-0.5 text-sm font-semibold tabular-nums text-ink">
                  {fp(c.price)}
                </p>
              ) : null}
            </div>
          );
        })}
      </div>
    </section>
  );
}
