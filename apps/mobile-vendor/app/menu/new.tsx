/**
 * NewMenuItemScreen — thin screen shell for creating a menu item.
 *
 * All visual logic lives in MenuItemForm. This screen:
 *  1. Wires the create + photo-upload mutations.
 *  2. Handles navigation (back + post-create).
 *  3. Provides the ChevronLeft back Pressable (form's backBtn fires router.back).
 */
import { ActivityIndicator, View } from 'react-native';
import { router } from 'expo-router';
import { getServerErrorMessage } from '@homechef/mobile-shared/api';
import { useFormDraft } from '@homechef/mobile-shared/hooks';
import { useToast, useAlert } from '@homechef/mobile-shared/ui';
import { theme } from '@homechef/mobile-shared/theme';
import {
  useVendorMenu,
  useCreateMenuItem,
  useUploadMenuPhoto,
  useCreateCategory,
} from '../../hooks/useVendorMenu';
import { MenuItemForm } from '../../components/vendor/MenuItemForm';
import { useOffersBakery } from '../../hooks/useChefVertical';
import { leaveTo } from '../../lib/navigation';
import type { MenuItemFormValues } from '../../components/vendor/MenuItemForm';
import { useState } from 'react';

const BLANK: MenuItemFormValues = {
  name: '',
  description: '',
  price: '',
  categoryId: '',
  isVeg: true,
  dietaryTags: [],
  allergens: [],
  isCombo: false,
  modifierGroups: [],
  comboItems: [],
  bakery: null,
  preparationTime: 15,
  hsn: '',
  availableDays: [],
};

export default function NewMenuItemScreen() {
  const { showAlert } = useAlert();
  const { data: menuData } = useVendorMenu();
  const createMutation = useCreateMenuItem();
  const isBakery = useOffersBakery();
  const createCategoryMutation = useCreateCategory();
  const { show: showToast } = useToast();

  // Persist the in-progress item so a background/kill/accidental back doesn't
  // wipe what the chef typed. Restored into initialValues once the load
  // resolves; cleared on a successful create.
  const { ready, draft, saveDraft, clearDraft } =
    useFormDraft<MenuItemFormValues>('menu-item-new');

  // The upload takes the item id per call. It must NOT be captured at render:
  // the id only exists once the create mutation resolves, and a setState in
  // this handler would not reach an already-constructed mutation — which is
  // exactly how new items used to save with their photos silently dropped.
  const uploadMutation = useUploadMenuPhoto();

  const categories = menuData?.categories ?? [];
  const isSaving = createMutation.isPending || uploadMutation.isPending;

  async function handleSave(values: MenuItemFormValues, localPhotoUris: string[]) {
    try {
      const result = await createMutation.mutateAsync({
        name: values.name,
        description: values.description,
        portionSize: values.portionSize,
        priceReview: values.priceReview,
        price: Number(values.price),
        categoryId: values.categoryId,
        isVeg: values.isVeg,
        dietaryTags: values.dietaryTags,
        allergens: values.allergens,
        isCombo: values.isCombo,
        modifierGroups: values.modifierGroups,
        comboItems: values.comboItems,
        bakery: values.bakery,
        preparationTime: values.preparationTime,
        hsn: values.hsn || undefined,
        availableDates: values.availableDates,
        availableDays: values.availableDays,
      });

      const createdId = result.item.id;

      // Upload queued photos sequentially. Failures stay non-blocking — the
      // item exists and photos can be added from the edit screen — but they
      // are counted and surfaced, because a silent drop is indistinguishable
      // from success to the chef.
      let failed = 0;
      for (const uri of localPhotoUris) {
        try {
          await uploadMutation.mutateAsync({ itemId: createdId, uri });
        } catch {
          failed += 1;
        }
      }

      clearDraft();
      if (failed > 0) {
        showToast({
          message: `${values.name} added, but ${failed} photo${failed > 1 ? 's' : ''} didn't upload. Add them from Edit.`,
          tone: 'error',
        });
      } else {
        showToast({ message: `${values.name} added to menu`, tone: 'success' });
      }
      leaveTo(router, '/(tabs)/menu');
    } catch (err: unknown) {
      showAlert(
        'Could not add item',
        getServerErrorMessage(err, 'Please check your details and try again.'),
      );
    }
  }

  async function handleCreateCategory(name: string) {
    return createCategoryMutation.mutateAsync(name);
  }

  // Wait for the draft load to resolve before mounting the form — it seeds its
  // local state from initialValues once, so the restored draft must be ready.
  if (!ready) {
    return (
      <View style={{ flex: 1, backgroundColor: theme.colors.bone, justifyContent: 'center' }}>
        <ActivityIndicator color={theme.colors.ink.muted} />
      </View>
    );
  }

  return (
    <MenuItemForm
      mode="new"
      initialValues={draft ?? BLANK}
      categories={categories}
      menuItems={(menuData?.items ?? []).map((m) => ({ id: m.id, name: m.name }))}
      isBakery={isBakery}
      onSave={handleSave}
      isSaving={isSaving}
      onCreateCategory={handleCreateCategory}
      onBack={() => leaveTo(router, '/(tabs)/menu')}
      onDraftChange={saveDraft}
    />
  );
}
