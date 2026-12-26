import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { router } from 'expo-router';
import { ChevronLeft, Plus, Trash2 } from 'lucide-react-native';
import { getServerErrorMessage } from '@homechef/mobile-shared/api';
import { theme } from '@homechef/mobile-shared/theme';
import { Button, KeyboardAwareScrollView, useAlert } from '@homechef/mobile-shared/ui';
import { ComboComposer } from '../../components/vendor/ComboComposer';
import { DishPicker, PortionFields } from '../../components/vendor/DishPicker';
import { useVendorMenu } from '../../hooks/useVendorMenu';
import {
  useMyDailyMenu,
  useSaveDailyMenu,
  type DailyMenuItemInput,
  type MealSlot,
  type MealVariant,
} from '../../hooks/useMealPlans';
import { useKitchenMarket } from '../../hooks/useKitchenMarket';
import { menuCalendar, menuSaved } from '../../lib/daily-menu';
import { currencySymbol } from '../../lib/format';

// #405/#406 — per-DATE menu builder. Unlike the fixed weekly grid, each calendar
// date can hold MULTIPLE dishes per slot, and any dish can be a combo/thali
// (bundle) with a set price. Reuses the weekly-menu editor's look + save pattern.

const SLOTS: { slot: MealSlot; label: string }[] = [
  { slot: 'lunch', label: 'Lunch' },
  { slot: 'dinner', label: 'Dinner' },
];
const VARIANTS: { variant: MealVariant; label: string }[] = [
  { variant: 'veg', label: 'Veg' },
  { variant: 'nonveg', label: 'Non-veg' },
];

function labelFor(iso: string): { dow: string; day: string } {
  const d = new Date(iso + 'T00:00:00');
  return {
    dow: d.toLocaleDateString('en-IN', { weekday: 'short' }),
    day: d.toLocaleDateString('en-IN', { day: 'numeric', month: 'short' }),
  };
}

function blankRow(sortOrder: number): DailyMenuItemInput {
  return {
    slot: 'lunch',
    variant: 'veg',
    name: '',
    price: 0,
    isCombo: false,
    comboComponents: [],
    serves: 1,
    sortOrder,
  };
}

export default function DailyMenuScreen() {
  const market = useKitchenMarket();
  const symbol = currencySymbol(market?.currency);
  const { showAlert } = useAlert();
  const dates = useMemo(() => menuCalendar(new Date(), market?.timeZone), [market?.timeZone]);
  const [choice, setSelected] = useState<string>();
  const selected = choice ?? dates[0]!;
  const { data, isLoading, isError, refetch } = useMyDailyMenu(dates[0]!, dates[dates.length - 1]!);
  const { data: menu } = useVendorMenu();
  const menuItems = useMemo(
    () => (menu?.items ?? []).map((m) => ({ id: m.id, name: m.name })),
    [menu],
  );
  const save = useSaveDailyMenu();

  const [rows, setRows] = useState<DailyMenuItemInput[]>([]);
  const [isPublished, setIsPublished] = useState(false);

  // R13: row keys are stable client-only identities, kept in lockstep with
  // `rows` but never sent to the API (DailyMenuItemInput carries no id until
  // the server assigns one) — index-keying would misattribute Reanimated
  // entrance state / TextInput focus after a mid-list remove.
  const rowKeySeq = useRef(0);
  const [rowKeys, setRowKeys] = useState<string[]>([]);
  function nextRowKey(): string {
    rowKeySeq.current += 1;
    return `row-${rowKeySeq.current}`;
  }

  // Seed the editor from the selected date's saved menu.
  useEffect(() => {
    const day = data?.days.find((d) => d.date === selected);
    const items = day?.items ?? [];
    setRows(
      items.map((it, i) => ({
        slot: it.slot,
        variant: it.variant,
        name: it.name,
        description: it.description,
        price: it.price,
        isCombo: it.isCombo,
        comboComponents: it.comboComponents ?? [],
        menuItemId: it.menuItemId ?? null,
        portionSize: it.portionSize ?? '',
        serves: it.serves ?? 1,
        sortOrder: i,
      })),
    );
    setRowKeys(items.map(() => nextRowKey()));
    setIsPublished(day?.isPublished ?? false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, data]);

  function patchRow(i: number, patch: Partial<DailyMenuItemInput>) {
    setRows((prev) => prev.map((r, idx) => (idx === i ? { ...r, ...patch } : r)));
  }

  function validate(): string | null {
    for (const r of rows) {
      if (!r.name.trim()) return 'Every dish needs a name.';
      if (r.price < 0) return 'Price cannot be negative.';
      if (r.isCombo && (r.comboComponents.filter(Boolean).length < 2 || r.price <= 0))
        return 'A combo needs at least two items and a set price.';
    }
    return null;
  }

  async function onSave(publish: boolean) {
    if (!data || isError || save.isPending) return;
    const err = validate();
    if (err) {
      showAlert('Check the menu', err);
      return;
    }
    if (publish && rows.length === 0) {
      showAlert('Add a dish', 'Add at least one dish before publishing.');
      return;
    }
    try {
      const expected = { date: selected, isPublished: publish, items: rows };
      await save.mutateAsync(expected);
      const refreshed = await refetch();
      if (refreshed.isError || !menuSaved(expected, refreshed.data?.days ?? [])) {
        showAlert('Menu not confirmed', 'The saved dishes could not be verified. Reopen the date before retrying.');
        return;
      }
      setIsPublished(publish);
      showAlert(publish ? 'Published' : 'Saved', `${labelFor(selected).day} menu updated.`);
    } catch (e) {
      showAlert('Could not save', getServerErrorMessage(e, 'Please try again.'));
    }
  }

  return (
    <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
      <View style={styles.header}>
        <Pressable
          onPress={() => router.back()}
          hitSlop={8}
          accessibilityRole="button"
          accessibilityLabel="Go back"
          android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
        >
          {({ pressed }) => (
            <View style={pressed && Platform.OS === 'ios' && { opacity: 0.6 }}>
              <ChevronLeft size={24} color={theme.colors.ink.DEFAULT} />
            </View>
          )}
        </Pressable>
        <Text style={styles.title}>Daily menu</Text>
        <View style={{ width: 24 }} />
      </View>

      {/* Date strip */}
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.dateStrip}>
        {dates.map((iso) => {
          const active = iso === selected;
          const l = labelFor(iso);
          return (
            <Pressable
              key={iso}
              onPress={() => setSelected(iso)}
              accessibilityRole="tab"
              accessibilityState={{ selected: active }}
              accessibilityLabel={`${l.dow} ${l.day}`}
              android_ripple={{
                color: active ? `${theme.colors.paper}33` : `${theme.colors.ink.DEFAULT}14`,
                borderless: false,
              }}
            >
              {({ pressed }) => (
                <View
                  style={[
                    styles.dateChip,
                    active && styles.dateChipActive,
                    pressed && Platform.OS === 'ios' && { opacity: 0.7 },
                  ]}
                >
                  <Text style={[styles.dateDow, active && styles.dateTextActive]}>{l.dow}</Text>
                  <Text style={[styles.dateDay, active && styles.dateTextActive]}>{l.day}</Text>
                </View>
              )}
            </Pressable>
          );
        })}
      </ScrollView>

      {isLoading ? (
        <ActivityIndicator style={{ marginTop: theme.spacing[6] }} color={theme.colors.ink.DEFAULT} />
      ) : isError ? (
        <View style={styles.errorBlock}>
          <Text style={styles.empty}>Couldn't load this day's menu.</Text>
          <Pressable
            onPress={() => refetch()}
            accessibilityRole="button"
            accessibilityLabel="Retry loading menu"
            android_ripple={{ color: `${theme.colors.paper}33`, borderless: false }}
          >
            {({ pressed }) => (
              <View
                style={[
                  styles.retryBtn,
                  pressed && Platform.OS === 'ios' && { opacity: 0.85 },
                ]}
              >
                <Text style={styles.retryLabel}>Retry</Text>
              </View>
            )}
          </Pressable>
        </View>
      ) : (
        <KeyboardAwareScrollView contentContainerStyle={styles.scroll}>
          {rows.length === 0 ? (
            <Text style={styles.empty}>No dishes for this day yet. Add what you're cooking.</Text>
          ) : null}

          {rows.map((row, i) => (
            <View key={rowKeys[i] ?? `row-fallback-${i}`} style={styles.card}>
              <View style={styles.cardTop}>
                {/* Same picker as the weekly editor — the chef's own menu is
                    the source of truth in both places. */}
                <View style={styles.nameInput}>
                  <DishPicker
                    variant={row.variant}
                    name={row.name}
                    menuItemId={row.menuItemId}
                    placeholder={row.isCombo ? 'Name this thali' : 'Choose a dish'}
                    onPick={(p) =>
                      patchRow(i, {
                        menuItemId: p.menuItemId,
                        name: p.name,
                        price: p.price,
                        portionSize: p.portionSize ?? '',
                        serves: p.serves,
                      })
                    }
                    onTypeName={(t) => patchRow(i, { name: t, menuItemId: null })}
                  />
                </View>
                <Pressable
                  onPress={() => {
                    setRows((p) => p.filter((_, idx) => idx !== i));
                    setRowKeys((p) => p.filter((_, idx) => idx !== i));
                  }}
                  hitSlop={8}
                  accessibilityRole="button"
                  accessibilityLabel={row.name ? `Remove ${row.name}` : 'Remove dish'}
                  android_ripple={{ color: `${theme.colors.destructive.DEFAULT}14`, borderless: true }}
                >
                  {({ pressed }) => (
                    <View style={pressed && Platform.OS === 'ios' && { opacity: 0.6 }}>
                      <Trash2 size={18} color={theme.colors.destructive.DEFAULT} />
                    </View>
                  )}
                </Pressable>
              </View>

              <View style={styles.pillRow}>
                {SLOTS.map((s) => {
                  const active = row.slot === s.slot;
                  return (
                    <Pressable
                      key={s.slot}
                      onPress={() => patchRow(i, { slot: s.slot })}
                      accessibilityRole="radio"
                      accessibilityState={{ checked: active }}
                      accessibilityLabel={s.label}
                      android_ripple={{
                        color: active ? `${theme.colors.paper}33` : `${theme.colors.ink.DEFAULT}14`,
                        borderless: false,
                      }}
                    >
                      {({ pressed }) => (
                        <View
                          style={[
                            styles.pill,
                            active && styles.pillActive,
                            pressed && Platform.OS === 'ios' && { opacity: 0.7 },
                          ]}
                        >
                          <Text style={[styles.pillText, active && styles.pillTextActive]}>{s.label}</Text>
                        </View>
                      )}
                    </Pressable>
                  );
                })}
                {VARIANTS.map((v) => {
                  const active = row.variant === v.variant;
                  return (
                    <Pressable
                      key={v.variant}
                      onPress={() => patchRow(i, { variant: v.variant })}
                      accessibilityRole="radio"
                      accessibilityState={{ checked: active }}
                      accessibilityLabel={v.label}
                      android_ripple={{
                        color: active ? `${theme.colors.paper}33` : `${theme.colors.ink.DEFAULT}14`,
                        borderless: false,
                      }}
                    >
                      {({ pressed }) => (
                        <View
                          style={[
                            styles.pill,
                            active && styles.pillActive,
                            pressed && Platform.OS === 'ios' && { opacity: 0.7 },
                          ]}
                        >
                          <Text style={[styles.pillText, active && styles.pillTextActive]}>{v.label}</Text>
                        </View>
                      )}
                    </Pressable>
                  );
                })}
              </View>

              <View style={styles.priceRow}>
                <Text style={styles.priceLabel}>{symbol}</Text>
                <TextInput
                  value={row.price ? String(row.price) : ''}
                  onChangeText={(t) => patchRow(i, { price: Number(t.replace(/[^0-9.]/g, '')) || 0 })}
                  placeholder="Price"
                  placeholderTextColor={theme.colors.ink.muted}
                  keyboardType="numeric"
                  style={styles.priceInput}
                />
                <Text style={styles.comboLabel}>Combo / Thali</Text>
                <Switch
                  value={row.isCombo}
                  onValueChange={(v) => patchRow(i, { isCombo: v })}
                  trackColor={{ true: theme.colors.ink.DEFAULT }}
                  accessibilityLabel={`${row.name || 'This dish'} is a combo or thali, tap to toggle`}
                />
              </View>

              <PortionFields
                portionSize={row.portionSize ?? ''}
                serves={row.serves ?? 1}
                onChange={(patch) => patchRow(i, patch)}
              />

              {row.isCombo ? (
                <ComboComposer
                  menuItems={menuItems}
                  value={row.comboComponents}
                  onChange={(names) => patchRow(i, { comboComponents: names })}
                />
              ) : null}
            </View>
          ))}

          <Pressable
            onPress={() => {
              setRows((p) => [...p, blankRow(p.length)]);
              setRowKeys((p) => [...p, nextRowKey()]);
            }}
            accessibilityRole="button"
            accessibilityLabel="Add a dish"
            android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
          >
            {({ pressed }) => (
              <View
                style={[styles.addBtn, pressed && Platform.OS === 'ios' && { opacity: 0.6 }]}
              >
                <Plus size={18} color={theme.colors.ink.DEFAULT} />
                <Text style={styles.addBtnText}>Add dish</Text>
              </View>
            )}
          </Pressable>

          <View style={styles.publishRow}>
            {/* Status chip (UI-V2-SPEC §2 pill language) — tint bg + dark text
                of the same hue; published is operational-positive (success). */}
            <View style={[styles.statusChip, isPublished ? styles.statusChipLive : styles.statusChipDraft]}>
              <Text style={[styles.statusChipText, isPublished && styles.statusChipTextLive]}>
                {isPublished ? 'Published' : 'Draft'}
              </Text>
            </View>
            <Text style={styles.publishLabel}>
              {isPublished ? 'Customers can book this day' : 'Not visible to customers'}
            </Text>
          </View>
        </KeyboardAwareScrollView>
      )}

      <View style={styles.footer}>
        <View style={{ flex: 1 }}>
          <Button
            label="Save draft"
            variant="secondary"
            size="lg"
            onPress={() => onSave(false)}
            loading={save.isPending}
          />
        </View>
        <View style={{ flex: 1 }}>
          <Button label="Publish" size="lg" onPress={() => onSave(true)} loading={save.isPending} />
        </View>
      </View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.bone },
  header: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
  },
  title: { fontFamily: 'Geist-Bold', fontSize: 20, color: theme.colors.ink.DEFAULT },
  dateStrip: { paddingHorizontal: theme.spacing[4], gap: theme.spacing[2], paddingBottom: theme.spacing[2] },
  dateChip: {
    alignItems: 'center',
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[2],
    borderRadius: theme.radius.md,
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
    minWidth: 56,
  },
  dateChipActive: { backgroundColor: theme.colors.ink.DEFAULT, borderColor: theme.colors.ink.DEFAULT },
  dateDow: { fontFamily: 'Inter', fontSize: theme.typography.size.caption.size, color: theme.colors.ink.muted },
  dateDay: { fontFamily: 'Inter-SemiBold', fontSize: theme.typography.size.label.size, color: theme.colors.ink.DEFAULT },
  dateTextActive: { color: theme.colors.paper },
  scroll: { paddingHorizontal: theme.spacing[4], paddingBottom: theme.spacing[6], gap: theme.spacing[3] },
  empty: { fontFamily: 'Inter', color: theme.colors.ink.soft, marginTop: theme.spacing[4], textAlign: 'center' },
  card: {
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.md,
    padding: theme.spacing[3],
    gap: theme.spacing[2],
    ...theme.shadow[1],
  },
  errorBlock: { alignItems: 'center', gap: theme.spacing[3], marginTop: theme.spacing[6] },
  retryBtn: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[6],
    minHeight: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  retryLabel: { fontFamily: 'Inter-SemiBold', fontSize: theme.typography.size.bodySm.size, color: theme.colors.paper },
  cardTop: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[2] },
  nameInput: { flex: 1, fontFamily: 'Inter-SemiBold', fontSize: 16, color: theme.colors.ink.DEFAULT, paddingVertical: theme.spacing[1] },
  pillRow: { flexDirection: 'row', flexWrap: 'wrap', gap: theme.spacing[2] },
  pill: {
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[1],
    borderRadius: theme.radius.full,
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
  },
  pillActive: { backgroundColor: theme.colors.ink.DEFAULT, borderColor: theme.colors.ink.DEFAULT },
  pillText: { fontFamily: 'Inter', fontSize: theme.typography.size.bodySm.size, color: theme.colors.ink.muted },
  pillTextActive: { color: theme.colors.paper, fontFamily: 'Inter-SemiBold' },
  priceRow: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[2] },
  priceLabel: { fontFamily: 'Inter-SemiBold', color: theme.colors.ink.DEFAULT, fontVariant: ['tabular-nums'] },
  priceInput: { width: 80, fontFamily: 'Inter', color: theme.colors.ink.DEFAULT, fontVariant: ['tabular-nums'] },
  comboLabel: { marginLeft: 'auto', fontFamily: 'Inter', fontSize: theme.typography.size.bodySm.size, color: theme.colors.ink.soft },
  addBtn: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[2], paddingVertical: theme.spacing[2] },
  addBtnText: { fontFamily: 'Inter-SemiBold', color: theme.colors.ink.DEFAULT },
  publishRow: {
    marginTop: theme.spacing[2],
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[2],
  },
  publishLabel: { fontFamily: 'Inter', fontSize: theme.typography.size.bodySm.size, color: theme.colors.ink.soft },
  statusChip: {
    paddingHorizontal: theme.spacing[2],
    paddingVertical: 3,
    borderRadius: theme.radius.full,
    backgroundColor: theme.colors.mist.DEFAULT,
  },
  statusChipDraft: { backgroundColor: theme.colors.mist.DEFAULT },
  statusChipLive: { backgroundColor: theme.colors.success.tint },
  statusChipText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.soft,
  },
  statusChipTextLive: { color: theme.colors.success.soft },
  footer: { flexDirection: 'row', gap: theme.spacing[3], padding: theme.spacing[4], borderTopWidth: StyleSheet.hairlineWidth, borderTopColor: theme.colors.mist.DEFAULT },
});
