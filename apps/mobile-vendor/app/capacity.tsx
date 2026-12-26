import { useEffect, useState } from 'react';
import {
  ActivityIndicator,
  Platform,
  Pressable,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { router } from 'expo-router';
import { ChevronLeft } from 'lucide-react-native';
import { theme } from '@homechef/mobile-shared/theme';
import { Button, KeyboardAwareScrollView, useAlert } from '@homechef/mobile-shared/ui';
import {
  useCapacitySettings,
  useSetItemCapacity,
  useUpdateCapacitySettings,
} from '../hooks/useCapacity';
import { useQuery, useMutation } from '@tanstack/react-query';
import { api } from '../lib/api';
import { useVendorMenu } from '../hooks/useVendorMenu';

const HHMM = /^([01]\d|2[0-3]):[0-5]\d$/;

// slotWindowOrdered reports whether a slot's start precedes its end. True when
// either bound is blank/invalid (those are caught by the HH:MM check). Both are
// zero-padded "HH:MM", so a lexicographic compare equals a chronological one.
function slotWindowOrdered(start: string, end: string): boolean {
  if (!HHMM.test(start) || !HHMM.test(end)) return true;
  return start < end;
}

// Capacity & cutoff controls (#48): per-meal order cutoffs + auto-sold-out, and
// per-dish daily caps with today's remaining/sold counts.
export default function CapacityScreen() {
  const { showAlert } = useAlert();
  const { data: settings, isLoading } = useCapacitySettings();
  const updateSettings = useUpdateCapacitySettings();
  const setItemCap = useSetItemCapacity();
  const { data: menu } = useVendorMenu();

  const [cutoffEnabled, setCutoffEnabled] = useState(false);
  const [lunch, setLunch] = useState('');
  const [dinner, setDinner] = useState('');
  const [autoSoldOut, setAutoSoldOut] = useState(true);
  // Scheduled delivery slots (#51)
  const [slotsEnabled, setSlotsEnabled] = useState(false);
  const [lunchStart, setLunchStart] = useState('');
  const [lunchEnd, setLunchEnd] = useState('');
  const [dinnerStart, setDinnerStart] = useState('');
  const [dinnerEnd, setDinnerEnd] = useState('');
  const [lunchCap, setLunchCap] = useState('');
  const [dinnerCap, setDinnerCap] = useState('');
  const [hydrated, setHydrated] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [capDraft, setCapDraft] = useState('');

  useEffect(() => {
    if (hydrated || !settings) return;
    setCutoffEnabled(settings.cutoffEnabled);
    setLunch(settings.lunchCutoff ?? '');
    setDinner(settings.dinnerCutoff ?? '');
    setAutoSoldOut(settings.autoSoldOut);
    setSlotsEnabled(settings.slotsEnabled ?? false);
    setLunchStart(settings.lunchSlotStart ?? '');
    setLunchEnd(settings.lunchSlotEnd ?? '');
    setDinnerStart(settings.dinnerSlotStart ?? '');
    setDinnerEnd(settings.dinnerSlotEnd ?? '');
    const capStr = (n: number | null | undefined) => (n != null && n > 0 ? String(n) : '');
    setLunchCap(capStr(settings.lunchSlotCapacity));
    setDinnerCap(capStr(settings.dinnerSlotCapacity));
    setHydrated(true);
  }, [settings, hydrated]);

  function saveSettings() {
    const timeFields: [string, string][] = [
      ['Lunch cutoff', lunch],
      ['Dinner cutoff', dinner],
    ];
    if (slotsEnabled) {
      timeFields.push(
        ['Lunch slot start', lunchStart],
        ['Lunch slot end', lunchEnd],
        ['Dinner slot start', dinnerStart],
        ['Dinner slot end', dinnerEnd],
      );
    }
    for (const [label, v] of timeFields) {
      if (v !== '' && !HHMM.test(v)) {
        showAlert('Invalid time', `${label} must be HH:MM (24h), e.g. 10:00.`);
        return;
      }
    }
    if (slotsEnabled && (!slotWindowOrdered(lunchStart, lunchEnd) || !slotWindowOrdered(dinnerStart, dinnerEnd))) {
      showAlert('Invalid window', 'A slot start time must be before its end time.');
      return;
    }
    if (slotsEnabled && cutoffEnabled && (!slotWindowOrdered(lunch, lunchStart) || !slotWindowOrdered(dinner, dinnerStart))) {
      showAlert('Invalid cutoff', 'Close orders before the meal window starts.');
      return;
    }
    // Capacity: blank/0 → unlimited (null).
    const toCap = (s: string): number | null => {
      const n = parseInt(s.trim(), 10);
      return s.trim() === '' || isNaN(n) || n <= 0 ? null : n;
    };
    updateSettings.mutate(
      {
        cutoffEnabled,
        lunchCutoff: lunch,
        dinnerCutoff: dinner,
        autoSoldOut,
        slotsEnabled,
        lunchSlotStart: lunchStart,
        lunchSlotEnd: lunchEnd,
        dinnerSlotStart: dinnerStart,
        dinnerSlotEnd: dinnerEnd,
        lunchSlotCapacity: toCap(lunchCap),
        dinnerSlotCapacity: toCap(dinnerCap),
      },
      {
        onSuccess: () => showAlert('Saved', 'Your capacity settings are updated.'),
        onError: () => showAlert('Could not save', 'Please try again.'),
      },
    );
  }

  function startEdit(itemId: string, current?: number | null) {
    setEditingId(itemId);
    setCapDraft(current != null && current > 0 ? String(current) : '');
  }

  function saveCap(itemId: string) {
    const trimmed = capDraft.trim();
    const cap = trimmed === '' ? null : Math.max(0, parseInt(trimmed, 10) || 0);
    setItemCap.mutate(
      { itemId, dailyCapacity: cap },
      { onError: () => showAlert('Could not save', 'Please try again.') },
    );
    setEditingId(null);
  }

  if (isLoading) {
    return (
      <SafeAreaView style={styles.centered}>
        <ActivityIndicator color={theme.colors.ink.DEFAULT} />
      </SafeAreaView>
    );
  }

  const items = menu?.items ?? [];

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
        <Text style={styles.title}>Capacity & cutoffs</Text>
        <View style={{ width: 24 }} />
      </View>

      <KeyboardAwareScrollView contentContainerStyle={styles.scroll}>
        {/* Cutoffs */}
        <View style={styles.card}>
          <View style={styles.rowBetween}>
            <View style={{ flex: 1 }}>
              <Text style={styles.cardTitle}>Order cutoffs</Text>
              <Text style={styles.caption}>
                Use kitchen local time. Same-day orders close at the cutoff. Customers can still reserve future dates.
              </Text>
            </View>
            <Switch
              value={cutoffEnabled}
              onValueChange={setCutoffEnabled}
              trackColor={{ true: theme.colors.ink.DEFAULT }}
            />
          </View>

          {cutoffEnabled ? (
            <>
              <CutoffRow label="Lunch cutoff" value={lunch} onChange={setLunch} />
              <CutoffRow label="Dinner cutoff" value={dinner} onChange={setDinner} />
            </>
          ) : null}
        </View>

        {/* Auto sold-out */}
        <View style={styles.card}>
          <View style={styles.rowBetween}>
            <View style={{ flex: 1 }}>
              <Text style={styles.cardTitle}>Auto sold-out</Text>
              <Text style={styles.caption}>
                Hide a dish automatically when its daily cap is reached.
              </Text>
            </View>
            <Switch
              value={autoSoldOut}
              onValueChange={setAutoSoldOut}
              trackColor={{ true: theme.colors.ink.DEFAULT }}
            />
          </View>
        </View>

        {/* Scheduled delivery slots (#51) */}
        <View style={styles.card}>
          <View style={styles.rowBetween}>
            <View style={{ flex: 1 }}>
              <Text style={styles.cardTitle}>Scheduled delivery slots</Text>
              <Text style={styles.caption}>
                Let customers pick a lunch or dinner delivery window, with a cap per slot.
              </Text>
            </View>
            <Switch
              value={slotsEnabled}
              onValueChange={setSlotsEnabled}
              trackColor={{ true: theme.colors.ink.DEFAULT }}
            />
          </View>

          {slotsEnabled ? (
            <>
              <SlotEditor
                label="Lunch"
                start={lunchStart}
                end={lunchEnd}
                cap={lunchCap}
                onStart={setLunchStart}
                onEnd={setLunchEnd}
                onCap={setLunchCap}
              />
              <SlotEditor
                label="Dinner"
                start={dinnerStart}
                end={dinnerEnd}
                cap={dinnerCap}
                onStart={setDinnerStart}
                onEnd={setDinnerEnd}
                onCap={setDinnerCap}
              />
              <Text style={[styles.caption, { marginTop: theme.spacing[3] }]}>
                Leave a capacity blank for unlimited. The lunch/dinner cutoff above is each
                slot's order deadline.
              </Text>
            </>
          ) : null}
        </View>

        <Button
          label="Save settings"
          variant="primary"
          size="lg"
          loading={updateSettings.isPending}
          onPress={saveSettings}
        />

        <ServiceHours />

        {/* Per-dish daily caps */}
        <Text style={styles.sectionLabel}>Daily caps per dish</Text>
        <View style={styles.card}>
          {items.length === 0 ? (
            <Text style={styles.caption}>Add menu items first to set daily caps.</Text>
          ) : (
            items.map((it, i) => {
              const capped = it.dailyCapacity != null && it.dailyCapacity > 0;
              const editing = editingId === it.id;
              return (
                <View key={it.id} style={[styles.itemRow, i < items.length - 1 && styles.itemDivider]}>
                  <View style={{ flex: 1 }}>
                    <Text style={styles.itemName} numberOfLines={1}>{it.name}</Text>
                    <Text style={styles.itemSub}>
                      {capped
                        ? it.soldOut
                          ? `Sold out (cap ${it.dailyCapacity})`
                          : `${it.remainingToday ?? it.dailyCapacity} left today · cap ${it.dailyCapacity}`
                        : 'Unlimited'}
                    </Text>
                  </View>
                  {editing ? (
                    <View style={styles.editRow}>
                      <TextInput
                        style={styles.capInput}
                        placeholder="∞"
                        placeholderTextColor={theme.colors.ink.muted}
                        value={capDraft}
                        onChangeText={(t) => setCapDraft(t.replace(/[^0-9]/g, '').slice(0, 4))}
                        keyboardType="number-pad"
                        autoFocus
                      />
                      <Pressable
                        onPress={() => saveCap(it.id)}
                        hitSlop={8}
                        accessibilityRole="button"
                        accessibilityLabel={`Save daily cap for ${it.name}`}
                        android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
                      >
                        {({ pressed }) => (
                          <View style={pressed && Platform.OS === 'ios' && { opacity: 0.6 }}>
                            <Text style={styles.edit}>Save</Text>
                          </View>
                        )}
                      </Pressable>
                    </View>
                  ) : (
                    <Pressable
                      onPress={() => startEdit(it.id, it.dailyCapacity)}
                      hitSlop={8}
                      accessibilityRole="button"
                      accessibilityLabel={`Edit daily cap for ${it.name}`}
                      android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
                    >
                      {({ pressed }) => (
                        <View style={pressed && Platform.OS === 'ios' && { opacity: 0.6 }}>
                          <Text style={styles.edit}>Edit</Text>
                        </View>
                      )}
                    </Pressable>
                  )}
                </View>
              );
            })
          )}
        </View>
      </KeyboardAwareScrollView>
    </SafeAreaView>
  );
}

function CutoffRow({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (s: string) => void;
}) {
  return (
    <View style={styles.cutoffRow}>
      <Text style={styles.cutoffLabel}>{label}</Text>
      <TextInput
        style={styles.timeInput}
        placeholder="HH:MM"
        placeholderTextColor={theme.colors.ink.muted}
        value={value}
        onChangeText={(t) => onChange(t.replace(/[^0-9:]/g, '').slice(0, 5))}
        keyboardType="numbers-and-punctuation"
        maxLength={5}
      />
    </View>
  );
}

// SlotEditor — a slot's window (start–end) + per-day capacity, styled to match
// the cutoff rows (#51).
function SlotEditor({
  label,
  start,
  end,
  cap,
  onStart,
  onEnd,
  onCap,
}: {
  label: string;
  start: string;
  end: string;
  cap: string;
  onStart: (s: string) => void;
  onEnd: (s: string) => void;
  onCap: (s: string) => void;
}) {
  const onTime = (fn: (s: string) => void) => (t: string) =>
    fn(t.replace(/[^0-9:]/g, '').slice(0, 5));
  return (
    <View style={{ marginTop: theme.spacing[3] }}>
      <Text style={styles.cutoffLabel}>{label}</Text>
      <View style={styles.slotRow}>
        <TextInput
          style={styles.timeInputSm}
          placeholder="12:00"
          placeholderTextColor={theme.colors.ink.muted}
          value={start}
          onChangeText={onTime(onStart)}
          keyboardType="numbers-and-punctuation"
          maxLength={5}
          accessibilityLabel={`${label} window start`}
        />
        <Text style={styles.slotDash}>–</Text>
        <TextInput
          style={styles.timeInputSm}
          placeholder="14:00"
          placeholderTextColor={theme.colors.ink.muted}
          value={end}
          onChangeText={onTime(onEnd)}
          keyboardType="numbers-and-punctuation"
          maxLength={5}
          accessibilityLabel={`${label} window end`}
        />
        <View style={{ flex: 1 }} />
        <TextInput
          style={styles.capInput}
          placeholder="∞"
          placeholderTextColor={theme.colors.ink.muted}
          value={cap}
          onChangeText={(t) => onCap(t.replace(/[^0-9]/g, '').slice(0, 4))}
          keyboardType="number-pad"
          accessibilityLabel={`${label} capacity`}
        />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.bone },
  centered: { flex: 1, alignItems: 'center', justifyContent: 'center' },
  header: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
  },
  title: { fontFamily: 'Geist-Bold', fontSize: 20, color: theme.colors.ink.DEFAULT },
  scroll: { padding: theme.spacing[4], gap: theme.spacing[4], paddingBottom: theme.spacing[10] },
  card: {
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.md,
    padding: theme.spacing[4],
    ...theme.shadow[1],
  },
  rowBetween: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[3],
    minHeight: 56,
  },
  cardTitle: { fontFamily: 'Inter-SemiBold', fontSize: 16, color: theme.colors.ink.DEFAULT },
  caption: { fontFamily: 'Inter', fontSize: 13, color: theme.colors.ink.muted, marginTop: 2 },
  cutoffRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    marginTop: theme.spacing[3],
  },
  cutoffLabel: { fontFamily: 'Inter', fontSize: 15, color: theme.colors.ink.DEFAULT },
  slotRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[2],
    marginTop: theme.spacing[2],
  },
  slotDash: { fontFamily: 'Inter', fontSize: 15, color: theme.colors.ink.muted },
  timeInputSm: {
    width: 72,
    fontFamily: 'Inter-SemiBold',
    fontSize: 15,
    color: theme.colors.ink.DEFAULT,
    textAlign: 'center',
    paddingVertical: theme.spacing[2],
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.DEFAULT,
  },
  timeInput: {
    width: 90,
    fontFamily: 'Inter-SemiBold',
    fontSize: 15,
    color: theme.colors.ink.DEFAULT,
    textAlign: 'center',
    paddingVertical: theme.spacing[2],
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.DEFAULT,
  },
  sectionLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 13,
    letterSpacing: 0.3,
    textTransform: 'uppercase',
    color: theme.colors.ink.soft,
  },
  itemRow: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingVertical: theme.spacing[3],
    minHeight: 56,
  },
  itemDivider: {
    borderBottomWidth: StyleSheet.hairlineWidth,
    borderBottomColor: theme.colors.mist.DEFAULT,
  },
  itemName: { fontFamily: 'Inter-SemiBold', fontSize: 15, color: theme.colors.ink.DEFAULT },
  itemSub: {
    fontFamily: 'Inter',
    fontSize: 13,
    color: theme.colors.ink.muted,
    marginTop: 2,
    fontVariant: ['tabular-nums'],
  },
  edit: { fontFamily: 'Inter-SemiBold', fontSize: 14, color: theme.colors.ink.DEFAULT },
  editRow: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[3] },
  capInput: {
    width: 56,
    fontFamily: 'Inter-SemiBold',
    fontSize: 15,
    color: theme.colors.ink.DEFAULT,
    textAlign: 'center',
    paddingVertical: theme.spacing[1],
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.DEFAULT,
  },
});

type Hours = Record<string, { open: string; close: string }>;
const serviceDays = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday', 'sunday'];

function ServiceHours() {
  const { showAlert } = useAlert();
  const { data, refetch } = useQuery({
    queryKey: ['chef', 'profile', 'service-hours'],
    queryFn: () => api.get<{ operatingHours: Hours }>('/chef/profile').then(r => r.data.operatingHours),
  });
  const [draft, setDraft] = useState<Hours>();
  const hours = draft ?? data;
  const save = useMutation({
    mutationFn: (operatingHours: Hours) => api.put('/chef/profile', { operatingHours }),
    onSuccess: async () => {
      await refetch();
      setDraft(undefined);
      showAlert('Saved', 'Kitchen hours updated.');
    },
    onError: () => showAlert('Could not save hours', 'Please try again.'),
  });
  if (!hours) return null;
  return (
    <>
      <Text style={styles.sectionLabel}>Kitchen hours</Text>
      <View style={styles.card}>
        <Text style={styles.caption}>Use local time. A dinner or lunch slot must start during opening hours.</Text>
        {serviceDays.map(day => {
          const row = hours[day];
          return (
            <View key={day}>
              <View style={styles.rowBetween}>
                <Text style={styles.cardTitle}>{day[0]?.toUpperCase()}{day.slice(1)}</Text>
                <Switch accessibilityLabel={day} value={!!row} onValueChange={enabled => {
                  const next = { ...hours };
                  if (enabled) next[day] = { open: '', close: '' };
                  else delete next[day];
                  setDraft(next);
                }} />
              </View>
              {row && <View style={styles.rowBetween}>
                {(['open', 'close'] as const).map(key => (
                  <TextInput key={key} accessibilityLabel={day + ' ' + key} style={styles.timeInput}
                    value={row[key]} maxLength={5} placeholder="HH:MM" keyboardType="numbers-and-punctuation"
                    onChangeText={text => setDraft({ ...hours, [day]: { ...row, [key]: text } })} />
                ))}
              </View>}
            </View>
          );
        })}
        {draft && <Button label="Save kitchen hours" variant="primary" size="lg" loading={save.isPending}
          onPress={() => {
            if (!Object.keys(draft).length || Object.values(draft).some(r =>
              !HHMM.test(r.open) || !HHMM.test(r.close) || r.open >= r.close)) {
              showAlert('Check hours', 'Open at least one day and enter each start and end time in 24-hour format.');
              return;
            }
            save.mutate(draft);
          }} />}
      </View>
    </>
  );
}
