/**
 * MenuItemForm — shared form body for new.tsx and [itemId]/edit.tsx.
 *
 * Design language: v2 "canvas + cards" (UI-V2-SPEC) — bone canvas, white
 * group cards per labelled section, bone-filled inputs, dropdowns for the
 * single-choice fields and ink-fill pill chips for the multi-select ones.
 * Single-column.
 */
import { useEffect, useRef, useState } from 'react';
import {
  AccessibilityInfo,
  Button,
  Switch,
  ActivityIndicator,
  Animated,
  Linking,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { KeyboardStickyView } from 'react-native-keyboard-controller';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import { SafeAreaView, useSafeAreaInsets } from 'react-native-safe-area-context';
import { Image } from 'expo-image';
import * as ImagePicker from 'expo-image-picker';
import { router } from 'expo-router';
import { ChevronLeft, Plus } from 'lucide-react-native';
import { theme } from '@homechef/mobile-shared/theme';
import { useToast, useAlert } from '@homechef/mobile-shared/ui';
import { validationSummary } from '../../lib/menu-validation';
import { useMutation, useQuery } from '@tanstack/react-query';
import { DishReview } from './DishReview';
import { api } from '../../lib/api';
import { comparison, fillBlanks, risk, validReview, type Comparison, type Review } from '../../../../packages/chef-assist/menu';
import { pricingHint } from '../../lib/pricing-guidance';
import { DIET_OPTIONS, ALLERGEN_OPTIONS } from '@homechef/mobile-shared/dietary';
import { SelectField } from '../SelectField';
import {
  categoryIdForName,
  categoryNameForId,
  prepTimeForLabel,
  prepTimeLabel,
} from '../../lib/menuSelectOptions';
import { DietIcon } from './DietIcon';
import { ModifierComboEditor } from './ModifierComboEditor';
import { BakerySpecEditor } from './BakerySpecEditor';
import { useKitchenMarket } from '../../hooks/useKitchenMarket';
import { currencySymbol } from '../../lib/format';
import type {
  MenuItemImage,
  Category,
  ModifierGroupInput,
  ComboItemInput,
  BakerySpecInput,
} from '../../hooks/useVendorMenu';

// ---- Constants ---------------------------------------------------------------

const PREP_TIME_OPTIONS = [5, 10, 15, 20, 30, 45, 60] as const;
type PrepTime = (typeof PREP_TIME_OPTIONS)[number];

// Keep menu photos light — reject anything over 5 MB after the picker's own
// compression. (Images are captured/picked at quality 0.6.)
const MAX_IMAGE_BYTES = 5 * 1024 * 1024;

// Generic neutral-grey blurhash — no per-photo hash is computed server-side,
// so every thumbnail fades in against the same soft placeholder instead of a
// hard white/grey flash (R2/R13).
const PHOTO_BLURHASH = 'L6PZfSi_.AyE_3t7t7R**0o#DgR4';

// Diet tags the chef adds beyond the veg/non-veg toggle (#41). "vegetarian" is
// excluded — that's the DIET toggle's job.
const EXTRA_DIET_OPTIONS = DIET_OPTIONS.filter((o) => o.value !== 'vegetarian');

// ---- Public types ------------------------------------------------------------

export interface MenuItemFormValues {
  name: string;
  description: string;
  price: string;
  portionSize?: string;
  priceReview?: Review;
  categoryId: string;
  isVeg: boolean;
  // Extra diet tags + declared allergens (#41).
  dietaryTags: string[];
  allergens: string[];
  // Add-ons / combos (#52).
  isCombo: boolean;
  modifierGroups: ModifierGroupInput[];
  comboItems: ComboItemInput[];
  // Bakery configurator (#1065). null = an ordinary item; only a bakery
  // kitchen ever sees the editor.
  bakery: BakerySpecInput | null;
  preparationTime: number;
  // HSN/SAC — optional. Backend defaults to 996331 (restaurant
  // services) when empty. Most chefs leave this alone; surfaces as
  // an "Advanced" field so it doesn't add visual noise to the
  // common case.
  hsn: string;
  // Weekly-menu schedule: weekdays (0=Sun..6=Sat) this dish is offered. Empty =
  // available every day. Lets the chef set a fixed rotation instead of toggling
  // availability daily — today's dishes auto-show for customers.
  availableDates?: string[];
  availableDays: number[];
}

// DAY_OPTIONS drives the weekly-menu day chips (0=Sun..6=Sat), matching the
// backend AvailableDays convention.
const DAY_OPTIONS: ReadonlyArray<{ value: number; label: string }> = [
  { value: 0, label: 'Sun' },
  { value: 1, label: 'Mon' },
  { value: 2, label: 'Tue' },
  { value: 3, label: 'Wed' },
  { value: 4, label: 'Thu' },
  { value: 5, label: 'Fri' },
  { value: 6, label: 'Sat' },
];

export interface MenuItemFormProps {
  /** "new" or "edit" — drives title, right-header action, and delete affordance */
  mode: 'new' | 'edit';
  /** Initial field values. For "new" pass the blank defaults. */
  initialValues: MenuItemFormValues;
  /** Existing uploaded photos (edit mode only). */
  existingPhotos?: MenuItemImage[];
  /** All available categories from the menu cache. */
  categories: Category[];
  /** The chef's other menu items, for the combo builder's item picker (#52). */
  menuItems?: { id: string; name: string }[];
  /** True for a bakery kitchen — reveals the cake configurator (#1065). */
  isBakery?: boolean;
  /** Called when the chef confirms deletion (edit mode only). */
  onDelete?: () => void;
  /** True while the delete mutation is in-flight. */
  isDeleting?: boolean;
  /** Called with the final validated values when the chef saves. */
  onSave: (values: MenuItemFormValues, localPhotoUris: string[]) => void;
  /** True while the save mutation is in-flight. */
  isSaving: boolean;
  /** Called when the chef taps the − (remove) button on an existing photo. */
  onRemoveExistingPhoto?: (imageId: string) => void;
  /** Called after each new photo is picked (uri). Parent uploads immediately if
   *  in edit mode, or queues for post-create in new mode. */
  onAddPhoto?: (uri: string) => void;
  /** True while a photo upload is in-flight (edit mode). */
  isUploadingPhoto?: boolean;
  /** Called when the chef taps a "+ New category" and confirms a name. */
  onCreateCategory?: (name: string) => Promise<Category>;
  /** Called when the chef confirms they want to back out. Parent owns the
   *  actual navigation. */
  onBack: () => void;
  /** Called on every field change with the current values so the parent can
   *  persist an in-progress draft (new mode only). Photo URIs are local file
   *  paths that may dangle across cold starts, so they're intentionally not
   *  part of the draft. */
  onDraftChange?: (values: MenuItemFormValues) => void;
}

// ---- Inline sub-components --------------------------------------------------

interface FormFieldProps {
  label: string;
  error?: string;
  children: React.ReactNode;
}

function FormField({ label, error, children }: FormFieldProps) {
  return (
    <View style={fieldStyles.root}>
      <Text style={fieldStyles.label}>{label}</Text>
      {children}
      {error ? <Text style={fieldStyles.error}>{error}</Text> : null}
    </View>
  );
}

const fieldStyles = StyleSheet.create({
  // Fields live inside a padded white card — spacing only, no hairlines.
  root: {
    marginBottom: theme.spacing[3],
  },
  label: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    letterSpacing: 0.3,
    marginBottom: theme.spacing[1],
  },
  error: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.destructive.DEFAULT,
    marginTop: theme.spacing[1],
  },
});

// ---- Selector chips (UI-V2-SPEC §5) ------------------------------------------
// radius.full pills — selected = ink fill + paper text; unselected = paper bg
// + mist.strong border + ink.soft text. Matches the menu screen category chips.

const chipStyles = StyleSheet.create({
  root: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: theme.spacing[2],
    minHeight: 36,
    paddingHorizontal: theme.spacing[3],
    borderRadius: theme.radius.full,
    backgroundColor: theme.colors.paper,
    borderWidth: 1,
    borderColor: theme.colors.mist.strong,
  },
  rootActive: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderColor: theme.colors.ink.DEFAULT,
  },
  label: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
  },
  labelActive: { color: theme.colors.paper },
  labelTabular: { fontVariant: ['tabular-nums'] },
});

// ---- Diet chip ------------------------------------------------------------------

interface DietTabProps {
  label: string;
  /** Identifies which option this tab represents. Drives the persistent
   *  green/red DietIcon — does NOT change based on active state. */
  optionIsVeg: boolean;
  active: boolean;
  onPress: () => void;
}

function DietTab({ label, optionIsVeg, active, onPress }: DietTabProps) {
  return (
    <Pressable
      onPress={onPress}
      hitSlop={6}
      accessibilityRole="radio"
      accessibilityState={{ checked: active }}
      accessibilityLabel={label}
      android_ripple={{
        color: active ? `${theme.colors.paper}33` : `${theme.colors.ink.DEFAULT}14`,
        borderless: false,
      }}
    >
      {({ pressed }) => (
        <View
          style={[
            chipStyles.root,
            active && chipStyles.rootActive,
            pressed && Platform.OS === 'ios' && { opacity: 0.7 },
          ]}
        >
          <DietIcon isVeg={optionIsVeg} size={12} />
          <Text style={[chipStyles.label, active && chipStyles.labelActive]}>
            {label}
          </Text>
        </View>
      )}
    </Pressable>
  );
}

// ---- Multi-select chip (diet tags + allergens, #41) -------------------------

interface MultiChipProps {
  label: string;
  active: boolean;
  onPress: () => void;
}

function MultiChip({ label, active, onPress }: MultiChipProps) {
  return (
    <Pressable
      onPress={onPress}
      hitSlop={6}
      accessibilityRole="checkbox"
      accessibilityState={{ checked: active }}
      accessibilityLabel={label}
      android_ripple={{
        color: active ? `${theme.colors.paper}33` : `${theme.colors.ink.DEFAULT}14`,
        borderless: false,
      }}
    >
      {({ pressed }) => (
        <View
          style={[
            chipStyles.root,
            active && chipStyles.rootActive,
            pressed && Platform.OS === 'ios' && { opacity: 0.7 },
          ]}
        >
          <Text style={[chipStyles.label, active && chipStyles.labelActive]}>{label}</Text>
        </View>
      )}
    </Pressable>
  );
}

// ---- Photo thumb + Add tile -------------------------------------------------

interface PhotoThumbProps {
  uri: string;
  onRemove?: () => void;
}

function PhotoThumb({ uri, onRemove }: PhotoThumbProps) {
  return (
    <View style={photoStyles.thumbWrap}>
      <Image
        source={{ uri }}
        style={photoStyles.thumbImg}
        contentFit="cover"
        placeholder={{ blurhash: PHOTO_BLURHASH }}
        transition={150}
        accessibilityLabel="Dish photo"
      />
      {onRemove ? (
        <Pressable
          onPress={onRemove}
          hitSlop={{ top: 12, right: 12, bottom: 12, left: 12 }}
          accessibilityRole="button"
          accessibilityLabel="Remove photo"
          style={photoStyles.removeBtnWrap}
          android_ripple={{ color: `${theme.colors.paper}55`, borderless: true }}
        >
          {({ pressed }) => (
            <View
              style={[
                photoStyles.removeBtn,
                pressed && Platform.OS === 'ios' && { opacity: 0.75 },
              ]}
            >
              <Text style={photoStyles.removeBtnText}>×</Text>
            </View>
          )}
        </Pressable>
      ) : null}
    </View>
  );
}

function PhotoAddTile({ onPress, uploading }: { onPress: () => void; uploading?: boolean }) {
  return (
    <Pressable
      onPress={onPress}
      disabled={uploading}
      accessibilityRole="button"
      accessibilityLabel="Add photo"
      android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
    >
      {({ pressed }) => (
        <View
          style={[
            photoStyles.addTile,
            (pressed || uploading) && { opacity: 0.65 },
          ]}
        >
          {uploading ? (
            <ActivityIndicator size="small" color={theme.colors.ink.muted} />
          ) : (
            <Plus size={20} color={theme.colors.ink.muted} strokeWidth={1.75} />
          )}
        </View>
      )}
    </Pressable>
  );
}

const photoStyles = StyleSheet.create({
  thumbWrap: { position: 'relative' },
  thumbImg: {
    width: 60,
    height: 60,
    borderRadius: theme.radius.md,
    backgroundColor: theme.colors.bone,
  },
  removeBtnWrap: {
    position: 'absolute',
    top: -6,
    right: -6,
  },
  removeBtn: {
    width: 20,
    height: 20,
    borderRadius: 10,
    backgroundColor: theme.colors.ink.DEFAULT,
    alignItems: 'center',
    justifyContent: 'center',
    borderWidth: 1.5,
    borderColor: theme.colors.paper,
  },
  removeBtnText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 13,
    lineHeight: 14,
    color: theme.colors.paper,
  },
  addTile: {
    width: 60,
    height: 60,
    borderRadius: theme.radius.md,
    borderWidth: 1,
    borderStyle: 'dashed',
    borderColor: theme.colors.mist.strong,
    backgroundColor: theme.colors.bone,
    alignItems: 'center',
    justifyContent: 'center',
  },
});

// ---- Main component ---------------------------------------------------------

export function MenuItemForm({
  mode,
  initialValues,
  existingPhotos = [],
  categories,
  menuItems,
  isBakery = false,
  onDelete,
  isDeleting = false,
  onSave,
  isSaving,
  onRemoveExistingPhoto,
  onAddPhoto,
  isUploadingPhoto = false,
  onCreateCategory,
  onBack,
  onDraftChange,
}: MenuItemFormProps) {
  const currency = useKitchenMarket()?.currency;
  const symbol = currencySymbol(currency);
  const { showAlert } = useAlert();
  const { show: showToast } = useToast();
  // validate() writes errors via setState; handleSave runs in the same tick and
  // would otherwise read the previous render's value.
  const errorsRef = useRef<Partial<Record<keyof MenuItemFormValues, string>>>({});

  // R14: scroll-to-first-error + focus on a failed save. name/description/price
  // all live in the DETAILS card; categoryId's error surfaces in the CATEGORY
  // card. Section y-offsets are captured via onLayout as each card is a direct
  // ScrollView child, so the layout y is already content-relative.
  const insets = useSafeAreaInsets();
  const scrollRef = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const nameInputRef = useRef<React.ComponentRef<typeof TextInput>>(null);
  const descriptionInputRef = useRef<React.ComponentRef<typeof TextInput>>(null);
  const priceInputRef = useRef<React.ComponentRef<typeof TextInput>>(null);
  const sectionOffsets = useRef<{ details?: number; category?: number }>({});

  function scrollToFirstError(errs: Partial<Record<keyof MenuItemFormValues, string>>) {
    const order: (keyof MenuItemFormValues)[] = ['name', 'description', 'price', 'categoryId'];
    const firstKey = order.find((k) => errs[k]);
    if (!firstKey) return;
    const offset =
      firstKey === 'categoryId' ? sectionOffsets.current.category : sectionOffsets.current.details;
    if (offset != null) {
      scrollRef.current?.scrollTo({ y: Math.max(0, offset - theme.spacing[4]), animated: true });
    }
    const focusRef =
      firstKey === 'name'
        ? nameInputRef
        : firstKey === 'description'
          ? descriptionInputRef
          : firstKey === 'price'
            ? priceInputRef
            : null;
    // Delay the focus call until after the scroll animation settles so the
    // keyboard doesn't yank the layout mid-scroll.
    if (focusRef) setTimeout(() => focusRef.current?.focus(), 320);
  }

  // No Reanimated dependency in this file, so Reduce Motion is read the same
  // way the shared UI primitives (Skeleton/SheetBase/Toast) do — via
  // AccessibilityInfo. Gates the sticky-footer slide-in below.
  const [reduceMotion, setReduceMotion] = useState(false);
  useEffect(() => {
    let mounted = true;
    AccessibilityInfo.isReduceMotionEnabled()
      .then((enabled) => {
        if (mounted) setReduceMotion(enabled);
      })
      .catch(() => {});
    const subscription = AccessibilityInfo.addEventListener('reduceMotionChanged', (enabled) => {
      setReduceMotion(enabled);
    });
    return () => {
      mounted = false;
      subscription.remove();
    };
  }, []);

  // Form state — plain useState mirrors profile.tsx's EditableField pattern
  const [name, setName] = useState(initialValues.name);
  const [description, setDescription] = useState(initialValues.description);
  const [photo, setPhoto] = useState('');
  const [reason, setReason] = useState('');
  const [acknowledged, setAcknowledged] = useState(false);
  const [portionSize, setPortionSize] = useState(initialValues.portionSize ?? '');
  const {data: policy} = useQuery({
    queryKey: ['chef','price-guide'],
    queryFn: () => api.get<{priceGuide?:number;photoReview:boolean}>('/chef/menu/price-guide').then(r=>r.data),
    retry: false,
  });
  const market = useMutation({
    mutationFn: (input:{name:string;portion:string}) => api.post<Comparison>('/chef/menu/compare',input).then(r=>r.data),
  });
  const [price, setPrice] = useState(initialValues.price);
  const [categoryId, setCategoryId] = useState(initialValues.categoryId);
  const [isVeg, setIsVeg] = useState(initialValues.isVeg);
  const [dietTags, setDietTags] = useState<string[]>(initialValues.dietaryTags ?? []);
  const [allergens, setAllergens] = useState<string[]>(initialValues.allergens ?? []);
  // Add-ons / combos (#52).
  const [modifierGroups, setModifierGroups] = useState<ModifierGroupInput[]>(initialValues.modifierGroups ?? []);
  const [comboItems, setComboItems] = useState<ComboItemInput[]>(initialValues.comboItems ?? []);
  const [isCombo, setIsCombo] = useState(initialValues.isCombo ?? false);
  const [bakery, setBakery] = useState<BakerySpecInput | null>(initialValues.bakery ?? null);
  const [preparationTime, setPreparationTime] = useState(initialValues.preparationTime);
  const [hsn, setHsn] = useState(initialValues.hsn);
  const [dateText, setDateText] = useState((initialValues.availableDates ?? []).join(', '));
  const exactDates = dateText.split(',').map(d => d.trim()).filter(Boolean);
  const [availableDays, setAvailableDays] = useState<number[]>(initialValues.availableDays ?? []);

  const toggleIn = (set: React.Dispatch<React.SetStateAction<string[]>>) => (value: string) =>
    set((prev) => (prev.includes(value) ? prev.filter((v) => v !== value) : [...prev, value]));

  // Local photo URIs (new-mode queuing or pre-upload preview)
  const [localPhotoUris, setLocalPhotoUris] = useState<string[]>([]);

  // Persist an in-progress draft on every field change (new mode only — the
  // parent only wires onDraftChange there). Text/selection fields only; photo
  // URIs are excluded (see prop doc).
  useEffect(() => {
    onDraftChange?.({
      name,
      description,
      price,
      portionSize,
      categoryId,
      isVeg,
      dietaryTags: dietTags,
      allergens,
      isCombo,
      modifierGroups,
      comboItems,
      bakery,
      preparationTime,
      hsn,
      availableDays,
      availableDates: exactDates,
    });
  }, [
    name,
    description,
    price,
    portionSize,
    categoryId,
    isVeg,
    dietTags,
    allergens,
    isCombo,
    modifierGroups,
    comboItems,
    bakery,
    preparationTime,
    hsn,
    availableDays,
    dateText,
    onDraftChange,
  ]);

  // Validation errors (surface on Save attempt)
  const [errors, setErrors] = useState<Partial<Record<keyof MenuItemFormValues, string>>>({});

  // Input polish: a visible 2px focus ring per field, error taking precedence
  // over focus so a red border never flickers to ink mid-correction.
  const [focusedField, setFocusedField] = useState<
    'name' | 'description' | 'price' | 'hsn' | 'newCat' | null
  >(null);
  function fieldBorderStyle(field: typeof focusedField, hasError: boolean) {
    if (hasError) return { borderColor: theme.colors.destructive.DEFAULT };
    if (focusedField === field) return { borderColor: theme.colors.ink.DEFAULT };
    return undefined;
  }

  // New category inline input
  const [showNewCatInput, setShowNewCatInput] = useState(false);
  const [newCatName, setNewCatName] = useState('');
  const [isCreatingCategory, setIsCreatingCategory] = useState(false);

  // Dirty detection for sticky footer animation
  const isDirty =
    name !== initialValues.name ||
    description !== initialValues.description ||
    portionSize !== (initialValues.portionSize ?? '') ||
    price !== initialValues.price ||
    categoryId !== initialValues.categoryId ||
    isVeg !== initialValues.isVeg ||
    dietTags.join('|') !== (initialValues.dietaryTags ?? []).join('|') ||
    allergens.join('|') !== (initialValues.allergens ?? []).join('|') ||
    isCombo !== (initialValues.isCombo ?? false) ||
    JSON.stringify(modifierGroups) !== JSON.stringify(initialValues.modifierGroups ?? []) ||
    JSON.stringify(comboItems) !== JSON.stringify(initialValues.comboItems ?? []) ||
    preparationTime !== initialValues.preparationTime ||
    hsn !== initialValues.hsn ||
    dateText !== (initialValues.availableDates ?? []).join(', ') ||
    availableDays.join('|') !== (initialValues.availableDays ?? []).join('|') ||
    localPhotoUris.length > 0 ||
    mode === 'new'; // new form is always "ready to save"

  const footerTranslate = useRef(new Animated.Value(mode === 'new' ? 0 : 80)).current;

  // Drive the sticky footer from an effect, not from the render body. Starting
  // an animation during render is a side effect on a path React may run more
  // than once (or throw away) per commit, which leaves the native view tree
  // being mutated for a render that never landed. The cleanup also stops an
  // in-flight animation when the screen unmounts — backing out mid-slide would
  // otherwise keep driving a view that is being torn down.
  //
  // Both the initial Animated.Value and isDirty's initial state already agree
  // per mode, so the first run is a no-op rather than an animation on mount.
  useEffect(() => {
    const to = isDirty ? 0 : 80;
    if (reduceMotion) {
      footerTranslate.setValue(to);
      return;
    }
    const anim = Animated.timing(footerTranslate, {
      toValue: to,
      duration: theme.motion.duration.default,
      useNativeDriver: true,
    });
    anim.start();
    return () => anim.stop();
  }, [isDirty, reduceMotion, footerTranslate, theme.motion.duration.default]);

  // ---- Validation -----------------------------------------------------------

  function validate(): boolean {
    const next: Partial<Record<keyof MenuItemFormValues, string>> = {};
    if ((dateText.trim() && !exactDates.length) || exactDates.length > 90 ||
        new Set(exactDates).size !== exactDates.length || exactDates.some(d =>
          !/^\d{4}-\d{2}-\d{2}$/.test(d) || !Number.isFinite(Date.parse(d)) ||
          new Date(d).toISOString().slice(0, 10) !== d)) {
      next.availableDates = 'Use unique dates in YYYY-MM-DD format, up to 90.';
    }
    if (name.trim().length < 3) next.name = 'Name must be at least 3 characters';
    if (description.trim().length < 20) next.description = 'Description must be at least 20 characters';
    const priceNum = Number(price);
    if (!price.trim() || isNaN(priceNum) || priceNum <= 0 || priceNum > 10_000) {
      next.price = `Price must be between ${symbol}1 and ${symbol}10,000`;
    }
    if (premium && !validReview(reason,acknowledged)) {
      next.price = 'Explain the price in 15–400 characters and confirm the retention risk.';
    }
    if (!categoryId) next.categoryId = 'Select a category';
    setErrors(next);
    errorsRef.current = next;
    return Object.keys(next).length === 0;
  }

  // ---- Handlers -------------------------------------------------------------

  const guide = policy?.priceGuide ?? (isBakery ? 2500 : 500);
  const priceGuidance = guide > 0 && Number(price) >= guide ? pricingHint(price, { isBakery: guide === 2500, currency }) : null;
  const premium = !!priceGuidance && (mode !== 'edit' || Number(price) !== Number(initialValues.price));

  function handleSave() {
    if (!validate()) {
      // Without this the button reads as broken: the offending field is
      // usually scrolled out of view, so nothing visibly happens.
      const summary = validationSummary(errorsRef.current);
      if (summary) showToast({ message: summary, tone: 'error' });
      // R14: also scroll to and focus the first invalid field so the chef
      // lands directly on what needs fixing instead of hunting for it.
      scrollToFirstError(errorsRef.current);
      return;
    }
    onSave(
      {
        name: name.trim(),
        description: description.trim(),
        price,
        portionSize,
        priceReview: premium ? {reason, acknowledged} : undefined,
        categoryId,
        isVeg,
        dietaryTags: dietTags,
        allergens,
        isCombo,
        // Drop blank groups/options so a half-filled row doesn't persist (#52).
        modifierGroups: modifierGroups
          .filter((g) => g.name.trim() !== '')
          .map((g) => ({ ...g, options: g.options.filter((o) => o.name.trim() !== '') }))
          .filter((g) => g.options.length > 0),
        comboItems: isCombo ? comboItems : [],
        // Drop unnamed choices — a half-filled row is not a product option.
        bakery: bakery
          ? { ...bakery, options: bakery.options.filter((o) => o.name.trim() !== '') }
          : null,
        preparationTime,
        hsn: hsn.trim(),
        availableDates: exactDates,
        availableDays: exactDates.length ? [] : [...availableDays].sort((a, b) => a - b),
      },
      localPhotoUris,
    );
  }

  function handleDelete() {
    showAlert(
      'Delete item?',
      'This dish will be permanently removed from your menu.',
      [
        { text: 'Cancel', style: 'cancel' },
        {
          text: 'Delete',
          style: 'destructive',
          onPress: () => onDelete?.(),
        },
      ],
    );
  }

  // Ask for the right OS permission up front; if denied, point the chef at
  // Settings instead of silently doing nothing.
  async function ensurePermission(kind: 'camera' | 'library'): Promise<boolean> {
    const res =
      kind === 'camera'
        ? await ImagePicker.requestCameraPermissionsAsync()
        : await ImagePicker.requestMediaLibraryPermissionsAsync();
    if (res.granted) return true;
    showAlert(
      kind === 'camera' ? 'Camera access needed' : 'Photo access needed',
      `Allow ${kind === 'camera' ? 'camera' : 'photo library'} access in Settings to ${
        kind === 'camera' ? 'take a photo of your dish' : 'choose a photo'
      }.`,
      [
        { text: 'Not now', style: 'cancel' },
        { text: 'Open Settings', onPress: () => void Linking.openSettings() },
      ],
    );
    return false;
  }

  function acceptImage(asset: ImagePicker.ImagePickerAsset): boolean {
    if (typeof asset.fileSize === 'number' && asset.fileSize > MAX_IMAGE_BYTES) {
      showAlert(
        'Photo too large',
        'Please use a photo under 5 MB — try cropping it or taking a new shot.',
      );
      return false;
    }
    return true;
  }

  function addPhoto(uri: string) {
    if (mode === 'edit') {
      // Upload immediately in edit mode; parent handles the API call.
      onAddPhoto?.(uri);
    } else {
      // Queue for after create in new mode.
      setLocalPhotoUris((prev) => [...prev, uri]);
    }
  }

  async function takePhoto() {
    if (!(await ensurePermission('camera'))) return;
    const result = await ImagePicker.launchCameraAsync({
      mediaTypes: ['images'],
      quality: 0.6,
      allowsEditing: true,
      aspect: [4, 3],
    });
    const asset = result.canceled ? null : result.assets[0];
    if (asset && acceptImage(asset)) {
      if (policy?.photoReview) setPhoto(asset.uri);
      else addPhoto(asset.uri);
    }
  }

  async function pickFromLibrary() {
    if (!(await ensurePermission('library'))) return;
    const result = await ImagePicker.launchImageLibraryAsync({
      mediaTypes: ['images'],
      quality: 0.6,
      allowsEditing: true,
      aspect: [4, 3],
    });
    const asset = result.canceled ? null : result.assets[0];
    if (asset && acceptImage(asset)) {
      if (policy?.photoReview) setPhoto(asset.uri);
      else addPhoto(asset.uri);
    }
  }

  // Let the chef take a live photo or pick from the library, with a clear
  // reminder to keep personal information out of the shot.
  function handleAddMedia() {
    showAlert(
      'Add a photo',
      (policy?.photoReview ? 'AI checks a smaller copy for lighting and suggests dish details. ' : '') + "Show the dish only — please don't include people's faces, IDs, addresses, vehicle number plates, or any personal information.",
      [
        { text: 'Take Photo', onPress: () => void takePhoto() },
        { text: 'Choose from Library', onPress: () => void pickFromLibrary() },
        { text: 'Cancel', style: 'cancel' },
      ],
    );
  }

  async function handleCreateCategory() {
    const trimmed = newCatName.trim();
    if (trimmed.length < 2 || !onCreateCategory) return;
    setIsCreatingCategory(true);
    try {
      const created = await onCreateCategory(trimmed);
      setCategoryId(created.id);
      setNewCatName('');
      setShowNewCatInput(false);
      showToast({ message: `Category "${trimmed}" created.`, tone: 'success' });
    } catch (err: unknown) {
      const msg =
        (err as { response?: { data?: { error?: string } } } | null)?.response?.data?.error ??
        'Could not add category. Try again.';
      showAlert('Category error', msg);
    } finally {
      setIsCreatingCategory(false);
    }
  }

  const totalPhotos = existingPhotos.length + localPhotoUris.length;
  const canAddMore = totalPhotos < 5;

  // ---- Render ---------------------------------------------------------------

  return (
    <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
      <View style={styles.flex}>
        {/* Command bar */}
        <View style={styles.commandBar}>
          <Pressable
            onPress={() => {
              // Dirty guard in new mode only — in edit the chef already
              // has server-saved state and can back out freely.
              if (
                mode === 'new' &&
                isDirty &&
                (name.trim() || description.trim() || price.trim())
              ) {
                showAlert(
                  'Discard changes?',
                  "Your new item hasn't been saved.",
                  [
                    { text: 'Keep editing', style: 'cancel' },
                    {
                      text: 'Discard',
                      style: 'destructive',
                      onPress: onBack,
                    },
                  ],
                );
                return;
              }
              onBack();
            }}
            hitSlop={8}
            accessibilityRole="button"
            accessibilityLabel="Go back"
            android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
          >
            {({ pressed }) => (
              <View
                style={[styles.backBtn, pressed && Platform.OS === 'ios' && { opacity: 0.6 }]}
              >
                <ChevronLeft size={22} color={theme.colors.ink.DEFAULT} strokeWidth={2} />
              </View>
            )}
          </Pressable>

          <Text style={styles.commandTitle} numberOfLines={1}>
            {mode === 'new' ? 'New item' : 'Edit item'}
          </Text>

          {mode === 'edit' && onDelete ? (
            <Pressable
              onPress={handleDelete}
              disabled={isDeleting}
              hitSlop={8}
              accessibilityRole="button"
              accessibilityLabel="Delete this item"
              style={styles.rightSlot}
              android_ripple={{ color: `${theme.colors.destructive.DEFAULT}14`, borderless: true }}
            >
              {({ pressed }) => (
                <Text
                  style={[
                    styles.deleteLabel,
                    (pressed || isDeleting) && { opacity: 0.6 },
                  ]}
                >
                  {isDeleting ? 'Deleting…' : 'Delete'}
                </Text>
              )}
            </Pressable>
          ) : (
            // Spacer to keep title centred
            <View style={styles.rightSlot} />
          )}
        </View>

        <KeyboardAwareScrollView
          ref={scrollRef}
          style={styles.scroll}
          bottomOffset={FOOTER_CLEARANCE}
          contentContainerStyle={styles.scrollContent}
          keyboardShouldPersistTaps="handled"
          showsVerticalScrollIndicator={false}
        >
          {!!photo && <DishReview uri={photo} canFill={!name.trim() || !description.trim()} finish={(uri,draft)=>{
            setPhoto('');
            if (draft) {
              const fields=fillBlanks(name,description,draft);
              if(fields.name)setName(fields.name);
              if(fields.description)setDescription(fields.description);
            }
            if(uri)addPhoto(uri);
          }} />}
          {/* PHOTOS section */}
          <Text style={styles.sectionLabel}>PHOTOS</Text>
          <View style={styles.card}>
            <ScrollView
              horizontal
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.photoStrip}
            >
              {existingPhotos.map((img) => (
                <PhotoThumb
                  key={img.id}
                  uri={img.url}
                  onRemove={onRemoveExistingPhoto ? () => onRemoveExistingPhoto(img.id) : undefined}
                />
              ))}
              {localPhotoUris.map((uri, idx) => (
                <PhotoThumb
                  key={`local-${idx}`}
                  uri={uri}
                  onRemove={() =>
                    setLocalPhotoUris((prev) => prev.filter((_, i) => i !== idx))
                  }
                />
              ))}
              {canAddMore && (
                <PhotoAddTile onPress={handleAddMedia} uploading={isUploadingPhoto} />
              )}
            </ScrollView>
            {isUploadingPhoto && (
              <Text style={styles.uploadingLabel}>Uploading…</Text>
            )}
            <Text style={styles.photoHint}>
              Up to 5 photos. First photo is shown to customers. Show the dish
              only — no faces, IDs, addresses, or other personal information.
            </Text>
          </View>

          {/* DETAILS section */}
          <Text style={styles.sectionLabel}>DETAILS</Text>
          <View
            style={styles.card}
            onLayout={(e) => {
              sectionOffsets.current.details = e.nativeEvent.layout.y;
            }}
          >
            {/* Name */}
            <FormField label="Item name" error={errors.name}>
              <TextInput
                ref={nameInputRef}
                value={name}
                onChangeText={(t) => {
                  setName(t);
                  if (errors.name) setErrors((e) => ({ ...e, name: undefined }));
                }}
                placeholder="e.g. Butter Chicken"
                placeholderTextColor={theme.colors.ink.muted}
                style={[
                  styles.textInput,
                  errors.name && styles.textInputError,
                  fieldBorderStyle('name', !!errors.name),
                ]}
                autoCapitalize="words"
                returnKeyType="next"
                onFocus={() => setFocusedField('name')}
                onBlur={() => setFocusedField((f) => (f === 'name' ? null : f))}
              />
            </FormField>

            {/* Description */}
            <FormField label="Description" error={errors.description}>
              <TextInput
                ref={descriptionInputRef}
                value={description}
                onChangeText={(t) => {
                  setDescription(t);
                  if (errors.description) setErrors((e) => ({ ...e, description: undefined }));
                }}
                placeholder="Tell customers what makes this dish special (min 20 chars)"
                placeholderTextColor={theme.colors.ink.muted}
                multiline
                numberOfLines={4}
                textAlignVertical="top"
                style={[
                  styles.textInput,
                  styles.textInputMultiline,
                  errors.description && styles.textInputError,
                  fieldBorderStyle('description', !!errors.description),
                ]}
                onFocus={() => setFocusedField('description')}
                onBlur={() => setFocusedField((f) => (f === 'description' ? null : f))}
              />
            </FormField>

            <FormField label="Portion size">
              <TextInput style={styles.textInput} value={portionSize} onChangeText={setPortionSize} placeholder="For example, 250 g" maxLength={60}/>
              <Text style={styles.priceHelp}>Compare local prices by dish and weight. Public dish references may be available.</Text>
              <Button title={market.isPending?'Checking…':'Compare prices'} disabled={!name || !portionSize || market.isPending}
                onPress={()=>market.mutate({name,portion:portionSize})}/>
              {market.variables?.name===name && market.variables?.portion===portionSize &&
                <Text accessibilityLiveRegion="polite" style={styles.priceHelp}>{market.data ? comparison(market.data) : market.isError ? 'Comparison unavailable. Check the weight or try later.' : ''}</Text>}
            </FormField>

            {/* Price — inline currency prefix + tabular value. Matches body-size
                inputs above for consistent rhythm; the dashboard / detail
                hero treatments are where the Geist-Bold display weight
                lives, not here on an inline form field. */}
            <FormField label="Price" error={errors.price}>
              <View
                style={[styles.priceRow, fieldBorderStyle('price', !!errors.price)]}
              >
                <Text style={styles.pricePrefix}>{symbol}</Text>
                <TextInput
                  ref={priceInputRef}
                  value={price}
                  onChangeText={(t) => {
                    setPrice(t);
                    setAcknowledged(false);
                    if (errors.price) setErrors((e) => ({ ...e, price: undefined }));
                  }}
                  placeholder="0"
                  placeholderTextColor={theme.colors.ink.muted}
                  keyboardType="decimal-pad"
                  style={[
                    styles.textInput,
                    styles.priceInput,
                    errors.price && styles.textInputError,
                  ]}
                  onFocus={() => setFocusedField('price')}
                  onBlur={() => setFocusedField((f) => (f === 'price' ? null : f))}
                />
              </View>
              {premium && <>
                <Text style={styles.priceWarn}>What justifies this price? (15–400 characters)</Text>
                <TextInput accessibilityLabel="Price explanation" style={styles.textInput} multiline maxLength={400} value={reason} onChangeText={setReason} placeholder="For example, a family pack for four adults"/>
                <View style={{flexDirection:'row',alignItems:'center',gap:8}}>
                  <Switch accessibilityLabel={risk} value={acknowledged} onValueChange={setAcknowledged}/>
                  <Text style={[styles.priceHelp,{flex:1}]}>{risk}</Text>
                </View>
              </>}
              {priceGuidance ? (
                <Text style={styles.priceWarn}>{priceGuidance.message}</Text>
              ) : (
                <Text style={styles.priceHelp}>
                  Price below what a restaurant charges for the same dish — that lower price
                  is why customers choose a home kitchen.
                </Text>
              )}
            </FormField>
          </View>

          {/* CATEGORY section */}
          <Text style={styles.sectionLabel}>CATEGORY</Text>
          <View
            style={styles.card}
            onLayout={(e) => {
              sectionOffsets.current.category = e.nativeEvent.layout.y;
            }}
          >
            {categories.length > 0 ? (
              <>
                {/* A dropdown, not a chip strip: a chef with a dozen categories
                    saw two of them, and the saved one was rarely among those. */}
                <SelectField
                  label="Category"
                  value={categoryNameForId(categories, categoryId)}
                  options={categories.map((cat) => cat.name)}
                  onChange={(name) => {
                    setCategoryId(categoryIdForName(categories, name));
                    if (errors.categoryId) setErrors((e) => ({ ...e, categoryId: undefined }));
                  }}
                  placeholder="Select a category"
                  searchPlaceholder="Search categories"
                  hasBorderBottom={false}
                  hasPadding={false}
                />
                <Pressable
                  onPress={() => setShowNewCatInput((v) => !v)}
                  hitSlop={8}
                  accessibilityRole="button"
                  accessibilityLabel="Add a new category"
                  style={styles.newCatToggle}
                >
                  <Text style={styles.newCatToggleLabel}>+ New category</Text>
                </Pressable>
              </>
            ) : (
              <Text style={styles.categoryHint}>
                No categories yet — name your first one below (e.g. Starters) to
                organize your menu.
              </Text>
            )}
            {errors.categoryId ? (
              <Text style={[fieldStyles.error, { marginTop: theme.spacing[2] }]}>
                {errors.categoryId}
              </Text>
            ) : null}
            {(showNewCatInput || categories.length === 0) && (
              <View style={styles.newCatRow}>
                <TextInput
                  value={newCatName}
                  onChangeText={setNewCatName}
                  placeholder="Category name (e.g. Starters)"
                  placeholderTextColor={theme.colors.ink.muted}
                  style={[styles.newCatInput, fieldBorderStyle('newCat', false)]}
                  autoCapitalize="words"
                  maxLength={40}
                  autoFocus
                  onFocus={() => setFocusedField('newCat')}
                  onBlur={() => setFocusedField((f) => (f === 'newCat' ? null : f))}
                />
                <Pressable
                  onPress={handleCreateCategory}
                  // Also disabled when the host screen wired no callback —
                  // otherwise the control looks live and silently does nothing,
                  // which is exactly how the edit screen shipped broken.
                  disabled={
                    isCreatingCategory ||
                    newCatName.trim().length < 2 ||
                    !onCreateCategory
                  }
                  accessibilityRole="button"
                  accessibilityLabel="Add category"
                  android_ripple={{ color: `${theme.colors.paper}33`, borderless: false }}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.newCatAdd,
                        (isCreatingCategory ||
                          newCatName.trim().length < 2 ||
                          !onCreateCategory) && styles.newCatAddDisabled,
                        pressed && Platform.OS === 'ios' && { opacity: 0.8 },
                      ]}
                    >
                      {isCreatingCategory ? (
                        <ActivityIndicator size="small" color={theme.colors.paper} />
                      ) : (
                        <Text style={styles.newCatAddLabel}>Add</Text>
                      )}
                    </View>
                  )}
                </Pressable>
              </View>
            )}
          </View>

          {/* DIET section — two-tab segmented control instead of a switch
              with a label that flips between Veg/Non-veg. The earlier UX
              made it easy to misread which state was actually saved; with
              fixed labels + persistent DietIcon colour per tab the active
              choice is unambiguous. */}
          <Text style={styles.sectionLabel}>DIET</Text>
          <View style={styles.card}>
            <View style={styles.tabBarWrap}>
              <View style={styles.dietTabBar}>
                <DietTab
                  label="Vegetarian"
                  optionIsVeg
                  active={isVeg}
                  onPress={() => setIsVeg(true)}
                />
                <DietTab
                  label="Non-vegetarian"
                  optionIsVeg={false}
                  active={!isVeg}
                  onPress={() => setIsVeg(false)}
                />
              </View>
            </View>
          </View>

          {/* DIETARY TAGS section (#41) — extra diet suitability beyond veg/non-veg */}
          <Text style={styles.sectionLabel}>DIETARY TAGS</Text>
          <View style={styles.card}>
            <View style={styles.wrapChips}>
              {EXTRA_DIET_OPTIONS.map((opt) => (
                <MultiChip
                  key={opt.value}
                  label={opt.label}
                  active={dietTags.includes(opt.value)}
                  onPress={() => toggleIn(setDietTags)(opt.value)}
                />
              ))}
            </View>
          </View>

          {/* ALLERGENS section (#41) — declared for customer safety + warnings */}
          <Text style={styles.sectionLabel}>ALLERGENS</Text>
          <View style={styles.card}>
            <Text style={styles.allergenHint}>
              Declare every allergen this dish contains — customers who flag these are warned.
            </Text>
            <View style={styles.wrapChips}>
              {ALLERGEN_OPTIONS.map((opt) => (
                <MultiChip
                  key={opt.value}
                  label={opt.label}
                  active={allergens.includes(opt.value)}
                  onPress={() => toggleIn(setAllergens)(opt.value)}
                />
              ))}
            </View>
          </View>

          {/* BAKERY configurator (#1065) — kitchens that bake. The prompt is
              the only place a meals kitchen discovers it can opt in later. */}
          {isBakery ? (
            <BakerySpecEditor spec={bakery} setSpec={setBakery} />
          ) : (
            <Pressable
              style={styles.card}
              accessibilityRole="button"
              accessibilityLabel="Sell cakes and bakes — open profile"
              onPress={() => router.push('/profile')}
            >
              <Text style={styles.bakeryPromptTitle}>Selling cakes or bread?</Text>
              <Text style={styles.categoryHint}>
                Turn on “I also sell cakes and bakes” in your profile to add sizes, shapes and
                a message-on-cake option. Same store, same orders.
              </Text>
            </Pressable>
          )}

          {/* ADD-ONS + COMBO sections (#52) */}
          <ModifierComboEditor
          basePrice={Number(price)}
            groups={modifierGroups}
            setGroups={setModifierGroups}
            isCombo={isCombo}
            setIsCombo={setIsCombo}
            comboItems={comboItems}
            setComboItems={setComboItems}
            menuItems={menuItems ?? []}
          />

          {/* PREP TIME section — own header so it sits in the same
              rhythm as CATEGORY (caps label + card + dropdown). */}
          <Text style={styles.sectionLabel}>PREP TIME</Text>
          <View style={styles.card}>
            <SelectField
              label="Time to prepare"
              value={prepTimeLabel(preparationTime)}
              options={PREP_TIME_OPTIONS.map(prepTimeLabel)}
              onChange={(label) => {
                const mins = prepTimeForLabel(label);
                if (mins !== null) setPreparationTime(mins as PrepTime);
              }}
              placeholder="Select prep time"
              searchPlaceholder="Search prep times"
              hasBorderBottom={false}
              hasPadding={false}
            />
          </View>

          {/* AVAILABLE DAYS — weekly-menu schedule. Pick the days this dish is
              offered; leave all off to serve it every day. Today's dishes then
              auto-show for customers without daily edits. */}
          <Text style={styles.sectionLabel}>AVAILABLE DAYS</Text>
          <View style={styles.card}>
            <Text style={styles.allergenHint}>
              {exactDates.length ? 'Only the exact dates below apply. Clear them to use weekdays.' : availableDays.length === 0
                ? 'Available every day. Pick specific days to set a weekly menu.'
                : 'Orderable only on the selected days.'}
            </Text>
            <FormField label="Exact dates (optional, comma separated)" error={errors.availableDates}>
              <TextInput value={dateText} onChangeText={setDateText} style={styles.textInput}
                placeholder="YYYY-MM-DD, YYYY-MM-DD" autoCorrect={false} multiline />
            </FormField>
            {!exactDates.length && <View style={styles.wrapChips}>
              {DAY_OPTIONS.map((opt) => (
                <MultiChip
                  key={opt.value}
                  label={opt.label}
                  active={availableDays.includes(opt.value)}
                  onPress={() =>
                    setAvailableDays((prev) =>
                      prev.includes(opt.value)
                        ? prev.filter((d) => d !== opt.value)
                        : [...prev, opt.value],
                    )
                  }
                />
              ))}
            </View>}
          </View>

          {/* HSN — advanced tax code, optional. Defaults to 996331
              (restaurant services SAC) when blank. Printed on the
              customer's GST invoice per Wave 3. */}
          <Text style={styles.sectionLabel}>HSN / SAC (OPTIONAL)</Text>
          <View style={styles.card}>
            <TextInput
              value={hsn}
              onChangeText={(v) => setHsn(v.replace(/[^0-9]/g, '').slice(0, 8))}
              placeholder="996331 (default — restaurant services)"
              placeholderTextColor={theme.colors.ink.muted}
              keyboardType="number-pad"
              maxLength={8}
              autoCorrect={false}
              style={[styles.textInput, styles.hsnInput, fieldBorderStyle('hsn', false)]}
              onFocus={() => setFocusedField('hsn')}
              onBlur={() => setFocusedField((f) => (f === 'hsn' ? null : f))}
            />
          </View>

          {/* Bottom padding to clear sticky footer */}
          <View style={{ height: 100 }} />
        </KeyboardAwareScrollView>

        {/* Sticky Save footer */}
        <KeyboardStickyView
          style={styles.footerAnchor}
          offset={{ opened: insets.bottom }}
          pointerEvents="box-none"
        >
        <Animated.View
          style={[styles.stickyFooter, { transform: [{ translateY: footerTranslate }] }]}
          pointerEvents={isDirty ? 'auto' : 'none'}
        >
          <SafeAreaView edges={['bottom']} style={styles.stickyFooterInner}>
            <Pressable
              onPress={handleSave}
              disabled={isSaving}
              accessibilityRole="button"
              accessibilityLabel={mode === 'new' ? 'Add item' : 'Save changes'}
              android_ripple={{ color: `${theme.colors.paper}33`, borderless: false }}
            >
              {({ pressed }) => (
                <View
                  style={[
                    styles.saveBtn,
                    (pressed || isSaving) && { opacity: 0.85 },
                  ]}
                >
                  {isSaving ? (
                    <ActivityIndicator color={theme.colors.paper} />
                  ) : (
                    <Text style={styles.saveBtnLabel}>
                      {mode === 'new' ? 'Add item' : 'Save changes'}
                    </Text>
                  )}
                </View>
              )}
            </Pressable>
          </SafeAreaView>
        </Animated.View>
        </KeyboardStickyView>
      </View>
    </SafeAreaView>
  );
}

// ---- Styles -----------------------------------------------------------------

// Height of the pinned Save bar above the keyboard, plus breathing room.
const FOOTER_CLEARANCE = 88;

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.bone },
  flex: { flex: 1 },

  // Command bar
  commandBar: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[3],
    paddingBottom: theme.spacing[3],
  },
  backBtn: {
    minWidth: 44,
    minHeight: 44,
    justifyContent: 'center',
  },
  commandTitle: {
    flex: 1,
    textAlign: 'center',
    fontFamily: 'Geist-Bold',
    fontSize: 22,
    lineHeight: 26,
    letterSpacing: -0.2,
    color: theme.colors.ink.DEFAULT,
  },
  rightSlot: {
    minWidth: 44,
    minHeight: 44,
    justifyContent: 'center',
    alignItems: 'flex-end',
  },
  deleteLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.destructive.DEFAULT,
    letterSpacing: 0.1,
  },

  // Scroll
  scroll: { flex: 1 },
  scrollContent: { paddingBottom: theme.spacing[6] },

  // Section label
  sectionLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 1.4,
    color: theme.colors.ink.muted,
    paddingHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[2],
  },

  bakeryPromptTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
    marginBottom: theme.spacing[1],
  },

  // Empty-state hint shown in the CATEGORY card when the chef has no
  // categories yet — points them at the inline "create your first one" field.
  categoryHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    lineHeight: 19,
    color: theme.colors.ink.soft,
  },

  // White group card on the bone canvas (UI-V2-SPEC §1)
  card: {
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.lg,
    ...theme.shadow[1],
    padding: theme.spacing[4],
    marginHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[4],
  },

  // Text inputs — bone fill inside the white cards. Transparent 1.5px border
  // by default; a focus ring (ink) or error ring (destructive) fills it in —
  // see fieldBorderStyle.
  textInput: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
    minHeight: 44,
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.md,
    borderWidth: 1.5,
    borderColor: 'transparent',
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[2],
  },
  textInputMultiline: {
    minHeight: 88,
    lineHeight: 22,
  },
  textInputError: {
    color: theme.colors.destructive.DEFAULT,
  },
  hsnInput: {
    fontFamily: 'Inter-SemiBold',
  },

  // Price input — currency prefix + value share one bone-filled field so it
  // reads as a single cohesive input instead of a floating numeral.
  priceRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[2],
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.md,
    borderWidth: 1.5,
    borderColor: 'transparent',
    paddingHorizontal: theme.spacing[3],
    minHeight: 44,
  },
  pricePrefix: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.soft,
    fontVariant: ['tabular-nums'],
  },
  priceHelp: {
    fontFamily: 'Inter-Regular',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.muted,
    marginTop: theme.spacing[2],
    lineHeight: 18,
  },
  priceWarn: {
    fontFamily: 'Inter-Medium',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.amber.DEFAULT,
    marginTop: theme.spacing[2],
    lineHeight: 18,
  },
  priceInput: {
    flex: 1,
    fontFamily: 'Inter-SemiBold',
    fontVariant: ['tabular-nums'],
    backgroundColor: 'transparent',
    paddingHorizontal: 0,
  },

  // Photo strip
  photoStrip: {
    gap: theme.spacing[3],
    flexDirection: 'row',
    alignItems: 'center',
  },
  uploadingLabel: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    marginTop: theme.spacing[2],
  },
  photoHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    marginTop: theme.spacing[2],
    lineHeight: 16,
  },

  // Diet tab strip — tabs carry their own pill chrome; the wrap is just
  // structure (card provides padding, no hairlines).
  tabBarWrap: {},

  // Opens the inline "name your category" row under the category dropdown.
  newCatToggle: {
    marginTop: theme.spacing[2],
    alignSelf: 'flex-start',
  },
  newCatToggleLabel: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    fontWeight: '600',
    color: theme.colors.ink.DEFAULT,
  },

  // New category inline row
  newCatRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[3],
    marginTop: theme.spacing[3],
  },
  newCatInput: {
    flex: 1,
    fontFamily: 'Inter',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
    minHeight: 44,
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.md,
    borderWidth: 1.5,
    borderColor: 'transparent',
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[2],
  },
  newCatAdd: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    minHeight: 44,
    justifyContent: 'center',
    alignItems: 'center',
  },
  newCatAddDisabled: {
    backgroundColor: theme.colors.mist.DEFAULT,
  },
  newCatAddLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.paper,
  },

  // Diet two-chip row — both options stay visible without horizontal scroll.
  dietTabBar: {
    flexDirection: 'row',
    gap: theme.spacing[2],
  },

  // Wrap-flow chips for the multi-select diet-tag + allergen sections (#41).
  wrapChips: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: theme.spacing[2],
  },
  allergenHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    lineHeight: 16,
    color: theme.colors.ink.soft,
    marginBottom: theme.spacing[3],
  },

  // Sticky footer — white bar lifted off the canvas with a top shadow
  // (UI-V2-SPEC §6-style elevation, no hairline).
  footerAnchor: { position: 'absolute', bottom: 0, left: 0, right: 0 },
  stickyFooter: {
    backgroundColor: theme.colors.paper,
    shadowColor: theme.colors.ink.DEFAULT,
    shadowOffset: { width: 0, height: -2 },
    shadowOpacity: 0.06,
    shadowRadius: 12,
    elevation: 8,
  },
  stickyFooterInner: {
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[3],
  },
  saveBtn: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.md,
    paddingVertical: theme.spacing[4],
    alignItems: 'center',
    justifyContent: 'center',
    minHeight: 52,
  },
  saveBtnLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.paper,
    letterSpacing: 0.2,
  },
});
