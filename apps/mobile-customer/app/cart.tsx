import { formatMoney } from "../lib/format";
import { useDeliveryQuote } from "../hooks/useDeliveryQuote";
import { useChef } from "../hooks/useChefs";
import React, { useState } from "react";
import {
  FlatList,
  Platform,
  Pressable,
  Text,
  TextInput,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { Image } from "expo-image";
import { router } from "expo-router";
import {
  ChevronLeft,
  Minus,
  Plus,
  Trash2,
  UtensilsCrossed,
} from "lucide-react-native";
import { customerColors, customerTheme } from "@homechef/mobile-shared/theme";
import { useCartStore } from "../store/cart-store";
import type { CartItem } from "../types/customer";
import { useRequireAccount } from "../hooks/useRequireAccount";
import { KeyboardAwareScrollView, useDialog } from "@homechef/mobile-shared/ui";

// Android ripple tints — translucent colours derived from existing tokens
// (never a new literal colour), matching the ChefCard/MenuItemCard convention.
const BACK_RIPPLE = `${customerColors.charcoal.DEFAULT}14`;
const STEPPER_RIPPLE = `${customerColors.coral.DEFAULT}22`;
const REMOVE_RIPPLE = `${customerColors.charcoal.DEFAULT}14`;
const CTA_RIPPLE = `${customerColors.canvas}33`;

// Full-screen cart. Replaces the old @gorhom/bottom-sheet CartSheet, which
// silently failed to open (gorhom v5 + reanimated v4 incompatibility) — so the
// "View cart" bar appeared to do nothing and the cart was unreachable from the
// chef screen. A plain route is robust and reads as "take me to the cart".
function CartItemRow({ item, currency }: { item: CartItem; currency: string }) {
  const updateQty = useCartStore((s) => s.updateQty);
  const removeItem = useCartStore((s) => s.removeItem);
  const setInstructions = useCartStore((s) => s.setInstructions);
  // Local state keeps typing smooth; the store trims only for persistence.
  const [note, setNote] = useState(item.instructions ?? "");

  return (
    <View className="py-3 border-b border-hairline gap-2">
      <View className="flex-row items-center gap-3">
        {item.imageUrl ? (
          <Image
            source={{ uri: item.imageUrl }}
            style={{ width: 60, height: 60, borderRadius: 12 }}
            contentFit="cover"
            placeholder={{ blurhash: "L6PZfSi_.AyE_3t7t7R**0o#DgR4" }}
            transition={150}
            accessible={false}
          />
        ) : (
          // Missing image — surface-soft placeholder + utensil glyph (R2):
          // required, not optional. No grey void.
          <View
            style={{ width: 60, height: 60, borderRadius: 12 }}
            className="bg-surface-soft items-center justify-center"
          >
            <UtensilsCrossed
              size={22}
              color={customerColors.charcoal.soft}
              strokeWidth={1.5}
            />
          </View>
        )}

        <View className="flex-1 gap-0.5">
          <Text
            className="text-sm font-semibold text-charcoal"
            numberOfLines={1}
          >
            {item.name}
          </Text>
          <Text
            className="text-xs text-charcoal-soft"
            style={{ fontVariant: ["tabular-nums"] }}
          >
            {formatMoney(item.price, currency)} each
          </Text>
          {item.bakerySummary ? (
            <Text className="text-xs text-charcoal-soft" numberOfLines={2}>
              {item.bakerySummary}
            </Text>
          ) : null}
          {item.modifiers && item.modifiers.length > 0 ? (
            <Text className="text-xs text-charcoal-soft" numberOfLines={2}>
              {item.modifiers.map((m) => m.optionName).join(", ")}
            </Text>
          ) : null}
        </View>

        {/* Qty stepper — coral accent. 44pt touch target via hitSlop, with a
            visible pressed state on both platforms (spec R5 + §3.5). */}
        <View className="flex-row items-center gap-1.5">
          <Pressable
            onPress={() => updateQty(item.lineId, item.quantity - 1)}
            accessibilityRole="button"
            accessibilityLabel={`Decrease quantity of ${item.name}`}
            hitSlop={8}
            android_ripple={{
              color: STEPPER_RIPPLE,
              borderless: true,
              radius: 18,
            }}
          >
            {({ pressed }) => (
              <View
                className={`w-8 h-8 rounded-full border border-hairline items-center justify-center bg-canvas ${
                  pressed && Platform.OS === "ios" ? "bg-surface-soft" : ""
                }`}
              >
                <Minus size={14} color={customerColors.charcoal.soft} />
              </View>
            )}
          </Pressable>

          <View className="w-7 h-7 rounded-full bg-coral-tint items-center justify-center">
            <Text
              className="text-xs font-semibold text-coral"
              style={{ fontVariant: ["tabular-nums"] }}
            >
              {item.quantity}
            </Text>
          </View>

          <Pressable
            onPress={() => updateQty(item.lineId, item.quantity + 1)}
            accessibilityRole="button"
            accessibilityLabel={`Increase quantity of ${item.name}`}
            hitSlop={8}
            android_ripple={{
              color: STEPPER_RIPPLE,
              borderless: true,
              radius: 18,
            }}
          >
            {({ pressed }) => (
              <View
                className={`w-8 h-8 rounded-full border border-coral items-center justify-center bg-canvas ${
                  pressed && Platform.OS === "ios" ? "bg-coral-tint" : ""
                }`}
              >
                <Plus size={14} color={customerColors.coral.DEFAULT} />
              </View>
            )}
          </Pressable>

          <Pressable
            onPress={() => removeItem(item.lineId)}
            accessibilityRole="button"
            accessibilityLabel={`Remove ${item.name}`}
            hitSlop={8}
            android_ripple={{
              color: REMOVE_RIPPLE,
              borderless: true,
              radius: 18,
            }}
          >
            {({ pressed }) => (
              <View
                className={`w-8 h-8 rounded-full bg-surface-soft items-center justify-center ml-1 ${
                  pressed && Platform.OS === "ios" ? "opacity-60" : ""
                }`}
              >
                <Trash2 size={14} color={customerColors.charcoal.soft} />
              </View>
            )}
          </Pressable>
        </View>
      </View>

      {/* Per-item special instructions — e.g. "no onions" on one dish. Plain
          "done" return key + blurOnSubmit so the keyboard dismisses cleanly
          (R9) instead of hunting for a dismiss affordance. */}
      <TextInput
        value={note}
        onChangeText={(t) => {
          setNote(t);
          setInstructions(item.lineId, t);
        }}
        placeholder="Add a note (e.g. no onions, less spicy)"
        placeholderTextColor={customerColors.charcoal.soft}
        maxLength={140}
        multiline
        textAlignVertical="top"
        returnKeyType="done"
        blurOnSubmit
        className="bg-surface-soft rounded-xl px-3 py-2.5 text-sm text-charcoal min-h-[60px]"
        accessibilityLabel={`Special instructions for ${item.name}`}
      />
    </View>
  );
}

export default function CartScreen() {
  const requireAccount = useRequireAccount();
  const allItems = useCartStore((s) => s.items);
  const dates = Array.from(new Set(allItems.map(i => i.serviceDate ?? ""))).sort();
  const [picked, setPicked] = useState("");
  const date = dates.includes(picked) ? picked : dates[0] ?? "";
  const items = allItems.filter(i => (i.serviceDate ?? "") === date);
  const total = items.reduce((sum, i) => sum + i.price * i.quantity, 0);
  const chefName = useCartStore((s) => s.chefName);
  const chefId = useCartStore((s) => s.chefId);
  const { data: chef } = useChef(chefId ?? "");
  const { data: preview, isPlaceholderData } = useDeliveryQuote(items.length ? chefId ?? undefined : undefined, {
    subtotal: total, fulfillment: "pickup",
  });
  const quote = isPlaceholderData ? undefined : preview;
  const currency = quote?.currency?.toUpperCase() ?? chef?.data?.currency ?? "INR";
  const hasHydrated = useCartStore((s) => s.hasHydrated);
  const clearCart = useCartStore((s) => s.clearCart);
  const dialog = useDialog();
  const baskets = useCartStore(s => s.baskets);
  const eligibleIds = useCartStore(s => s.eligibleChefIds);
  const selectBasket = useCartStore(s => s.selectBasket);
  const visibleBaskets = Object.values(baskets).filter(b => eligibleIds?.includes(b.chefId));

  // Confirmed, not immediate: this throws away every line plus their notes, and
  // it sits in the header where a mis-tap is easy.
  function confirmClearCart(): void {
    dialog.confirm({
      title: "Clear your cart?",
      message: "This removes every dish and any notes you added.",
      accentColor: customerColors.coral.DEFAULT,
      actions: [
        { label: "Keep it", cancel: true },
        { label: "Clear cart", destructive: true, onPress: clearCart },
      ],
    });
  }

  return (
    <SafeAreaView className="flex-1 bg-canvas" edges={["top", "bottom"]}>
      {/* Header — back chevron + title hierarchy (canonical spec §4) */}
      <View className="flex-row items-center px-4 py-3 border-b border-hairline">
        <Pressable
          onPress={() => router.back()}
          accessibilityRole="button"
          accessibilityLabel="Go back"
          hitSlop={10}
          android_ripple={{ color: BACK_RIPPLE, borderless: true, radius: 20 }}
        >
          {({ pressed }) => (
            <View
              style={
                pressed && Platform.OS === "ios" ? { opacity: 0.6 } : undefined
              }
            >
              <ChevronLeft size={26} color={customerColors.charcoal.DEFAULT} />
            </View>
          )}
        </Pressable>
        <View className="ml-2 flex-1">
          <Text className="text-xl font-bold text-charcoal font-display">
            Your Cart
          </Text>
          {chefName ? (
            <Text className="text-sm text-charcoal-soft">{chefName}</Text>
          ) : null}
        </View>
        {/* Emptying the cart one line at a time is the only way out today, and a
            cart is single-chef — someone switching kitchens has to clear it. */}
        {items.length > 0 ? (
          <Pressable
            onPress={confirmClearCart}
            accessibilityRole="button"
            accessibilityLabel="Clear cart"
            hitSlop={10}
            android_ripple={{
              color: REMOVE_RIPPLE,
              borderless: true,
              radius: 20,
            }}
          >
            {({ pressed }) => (
              <Text
                className="text-sm font-medium text-charcoal-soft"
                style={pressed ? { opacity: 0.6 } : undefined}
              >
                Clear
              </Text>
            )}
          </Pressable>
        ) : null}
      </View>

      {visibleBaskets.length > 1 ? (
        <View className="px-4 py-3 gap-2">
          {visibleBaskets.map(basket => (
            <Pressable key={basket.chefId} onPress={() => selectBasket(basket.chefId)}
              accessibilityRole="button" accessibilityLabel={`Open saved cart from ${basket.chefName}`}
              accessibilityState={{ selected: basket.chefId === chefId }}
              style={{ minHeight: 44, justifyContent: 'center' }}>
              <Text className="text-charcoal">{basket.chefName} · {basket.items.reduce((sum, item) => sum + item.quantity, 0)} items</Text>
            </Pressable>
          ))}
        </View>
      ) : null}
      {!hasHydrated ? (
        // R13: skip the empty state for one frame while AsyncStorage
        // rehydrates — otherwise a cold start with a saved cart flashes
        // "Your cart is empty" before popping the real items in.
        <View className="flex-1" />
      ) : items.length === 0 ? (
        <View className="flex-1 items-center justify-center px-6">
          <Text className="text-charcoal-soft text-base">
            Your cart is empty
          </Text>
        </View>
      ) : (
        <View className="flex-1">
          {dates.some(Boolean) && (
            <View className="px-4 py-3">
              <Text className="font-semibold text-charcoal">Check out one day at a time</Text>
              <View className="flex-row flex-wrap gap-2 mt-2">
                {dates.map(d => (
                  <Pressable key={d} accessibilityRole="radio" accessibilityState={{ selected: date === d }}
                    onPress={() => setPicked(d)} className={date === d ? "rounded-lg p-3 bg-coral" : "rounded-lg p-3 bg-surface-soft"}>
                    <Text className={date === d ? "text-white" : "text-charcoal"}>{d || "Other items"}</Text>
                  </Pressable>
                ))}
              </View>
            </View>
          )}
          <FlatList
            data={items}
            renderScrollComponent={(props) => <KeyboardAwareScrollView {...props} />}
            keyExtractor={(item) => item.lineId}
            renderItem={({ item }) => (
              <CartItemRow currency={currency} item={item} />
            )}
            contentContainerStyle={{ paddingHorizontal: 16, paddingBottom: 24 }}
            keyboardShouldPersistTaps="handled"
          />

          {/* Sticky checkout footer — top hairline + shadow[2] (spec item 5) */}
          <View
            className="bg-canvas border-t border-hairline px-4 pt-3 pb-4"
            style={{
              shadowColor: customerTheme.shadow[2].shadowColor,
              shadowOffset: { width: 0, height: -2 },
              shadowOpacity: customerTheme.shadow[2].shadowOpacity,
              shadowRadius: customerTheme.shadow[2].shadowRadius,
              elevation: customerTheme.shadow[2].elevation,
            }}
          >
            <View className="flex-row justify-between mb-3">
              <Text className="text-base font-semibold text-charcoal-soft">
                Food subtotal
              </Text>
              <Text
                className="text-base font-medium text-charcoal"
                style={{ fontVariant: ["tabular-nums"] }}
              >
                {formatMoney(total, currency)}
              </Text>
            </View>
            {quote && (
              <View className="mb-3">
                {quote.platformFee > 0 && <Text>Platform fee · {formatMoney(quote.platformFee, currency)}</Text>}
                {quote.taxLines?.map(row => <Text key={row.code}>{row.label} · {formatMoney(row.amount, currency)}</Text>)}
                <Text className="font-semibold">Before delivery · {formatMoney(quote.total, currency)}</Text>
              </View>
            )}
            <Pressable
              onPress={() => {
                // A guest can build a cart — that needs no account — but paying
                // does. This is where App Review 5.1.1(iv)'s "directly relevant"
                // line actually falls.
                if (!requireAccount("place an order")) return;
                router.push({ pathname: "/checkout", params: { serviceDate: date } });
              }}
              accessibilityLabel="Proceed to checkout"
              accessibilityRole="button"
              android_ripple={{ color: CTA_RIPPLE, borderless: false }}
            >
              {({ pressed }) => (
                <View
                  className={`rounded-lg items-center justify-center ${
                    pressed && Platform.OS === "ios"
                      ? "bg-coral-pressed"
                      : "bg-coral"
                  }`}
                  style={{ minHeight: 52 }}
                >
                  <Text className="text-canvas text-base font-semibold">
                    Proceed to Checkout
                  </Text>
                </View>
              )}
            </Pressable>
          </View>
        </View>
      )}
      {dialog.element}
    </SafeAreaView>
  );
}
