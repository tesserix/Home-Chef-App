import { useState } from 'react';
import {
  ActionSheetIOS,
  Modal,
  Platform,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { KeyboardAvoidingView } from 'react-native-keyboard-controller';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import { SafeAreaView } from 'react-native-safe-area-context';
import { router } from 'expo-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronLeft } from 'lucide-react-native';
import * as ImagePicker from 'expo-image-picker';
import * as DocumentPicker from 'expo-document-picker';
import { theme } from '@homechef/mobile-shared/theme';
import { EmptyState, Skeleton, useToast, useAlert } from '@homechef/mobile-shared/ui';
import { multipartConfig } from '@homechef/mobile-shared/api';
import { api } from '../../lib/api';
import { describeDocumentType } from '../../hooks/useExpiringDocuments';
import { ocrDocument } from '../../lib/ocr';
import { useKitchenMarketState } from '../../hooks/useKitchenMarket';
import { getMarket, type Market } from '../../lib/market';
import { FssaiOfferCard } from '../../components/vendor/FssaiOfferCard';

// Mirrors apps/api/models/document.go ChefDocumentResponse — the
// camelCase JSON keys the handler emits, NOT the Go struct names.
interface ChefDocument {
  id: string;
  type: string;
  fileName: string;
  fileUrl?: string;
  status: 'pending' | 'verified' | 'rejected';
  rejectionReason?: string;
  expiryDate?: string | null;
  createdAt: string;
}

// Which doc types are accepted as photos vs PDFs — keeps the action
// sheet relevant. Mirrors models.IsPhotoDoc in the Go backend.
function isPhotoDoc(type: string): boolean {
  return type.startsWith('kitchen_photo_') || type === 'profile_image';
}

// Auto-format a digit string into DD / MM / YYYY as the chef types.
function formatExpiryInput(raw: string): string {
  const d = raw.replace(/\D/g, '').slice(0, 8);
  const parts = [d.slice(0, 2), d.slice(2, 4), d.slice(4, 8)].filter(Boolean);
  return parts.join(' / ');
}

// Parse "DD / MM / YYYY" → ISO "YYYY-MM-DD". Returns null if the date is
// invalid or not in the future (an expiry must be ahead of today).
function expiryToISO(input: string): string | null {
  const m = input.replace(/\s/g, '').match(/^(\d{2})\/(\d{2})\/(\d{4})$/);
  if (!m) return null;
  const [, dd, mm, yyyy] = m;
  const day = Number(dd);
  const month = Number(mm);
  const year = Number(yyyy);
  if (month < 1 || month > 12 || day < 1 || day > 31) return null;
  const date = new Date(year, month - 1, day);
  if (
    date.getFullYear() !== year ||
    date.getMonth() !== month - 1 ||
    date.getDate() !== day
  ) {
    return null; // rolled over (e.g. 31/02) → not a real date
  }
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  if (date <= today) return null; // expiry must be in the future
  return `${yyyy}-${mm}-${dd}`;
}

function useChefDocuments() {
  return useQuery<ChefDocument[]>({
    queryKey: ['chef', 'documents'],
    queryFn: () => api.get<ChefDocument[]>('/chef/documents').then((r) => r.data),
    staleTime: 30_000,
  });
}

// What onboarding asks every chef for. A chef who skipped the step lands here
// with nothing on file, so the screen has to show what is still owed — not an
// empty list, which reads as "nothing to do".
function expectedDocs(market: Market): { type: string; why: string }[] {
  const isIndia = market.code === 'IN';
  return [
    {
      type: 'id_proof',
      why: isIndia
        ? 'Aadhaar, PAN or passport — proves who you are.'
        : "Passport or driver's licence — proves who you are.",
    },
    { type: 'address_proof', why: 'Shows where your kitchen operates from.' },
    {
      type: market.licenceDocType,
      why: isIndia
        ? 'Required by law before your menu can go live.'
        : 'Your council food business registration — required before your menu can go live.',
    },
  ];
}

/** An upload either replaces a document on file or adds one that is missing.
 *  Same picker, same expiry prompt — only the endpoint differs. */
type UploadTarget =
  | { mode: 'replace'; key: string; docId: string; type: string; expiryDate?: string | null }
  | { mode: 'add'; key: string; type: string };

function targetForDoc(doc: ChefDocument): UploadTarget {
  return {
    mode: 'replace',
    key: doc.id,
    docId: doc.id,
    type: doc.type,
    expiryDate: doc.expiryDate,
  };
}

interface UploadArgs {
  target: UploadTarget;
  uri: string;
  mimeType: string;
  filename: string;
  expiryDate?: string;
}

function useUploadDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ target, uri, mimeType, filename, expiryDate }: UploadArgs) => {
      const form = new FormData();
      form.append('file', { uri, name: filename, type: mimeType } as unknown as Blob);
      if (expiryDate) form.append('expiryDate', expiryDate);
      if (target.mode === 'add') {
        form.append('type', target.type);
        return api.post('/chef/documents', form, multipartConfig());
      }
      return api.post(
        `/chef/documents/${target.docId}/replace`,
        form,
        multipartConfig(),
      );
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['chef', 'documents'] });
      qc.invalidateQueries({ queryKey: ['chef', 'onboarding', 'status'] });
    },
  });
}

// Status chip per spec §2 — tint bg + darker text of the same hue, never a
// solid fill. Verified is operational-positive → functional success green
// (the vendor app carries zero persimmon; ink handles actions, this handles
// status) — mirrors profile.tsx's verified chip.
function StatusBadge({ status }: { status: ChefDocument['status'] }) {
  const palette = {
    verified: { bg: theme.colors.success.tint, fg: theme.colors.success.soft, text: 'Verified' },
    pending: { bg: theme.colors.amber.tint, fg: theme.colors.ink.DEFAULT, text: 'Under review' },
    rejected: { bg: theme.colors.destructive.tint, fg: theme.colors.destructive.DEFAULT, text: 'Needs re-upload' },
  }[status] ?? { bg: theme.colors.mist.DEFAULT, fg: theme.colors.ink.muted, text: status };
  return (
    <View style={[styles.badge, { backgroundColor: palette.bg }]}>
      <Text style={[styles.badgeText, { color: palette.fg }]}>{palette.text}</Text>
    </View>
  );
}

function expiryHint(doc: ChefDocument): { text: string; isUrgent: boolean } | null {
  if (!doc.expiryDate) return null;
  const expiry = new Date(doc.expiryDate);
  if (Number.isNaN(expiry.getTime())) return null;
  const days = Math.floor((expiry.getTime() - Date.now()) / (1000 * 60 * 60 * 24));
  if (days < 0) return { text: `Expired ${Math.abs(days)} day${days === -1 ? '' : 's'} ago`, isUrgent: true };
  if (days === 0) return { text: 'Expires today', isUrgent: true };
  if (days <= 7) return { text: `Expires in ${days} day${days === 1 ? '' : 's'}`, isUrgent: true };
  if (days <= 30) return { text: `Expires in ${days} days`, isUrgent: false };
  return { text: `Expires ${expiry.toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' })}`, isUrgent: false };
}

export default function DocumentsRenewScreen() {
  const { showAlert } = useAlert();
  const docsQuery = useChefDocuments();
  const reviewQuery = useQuery({
    queryKey: ['chef', 'onboarding', 'status'],
    queryFn: () => api.get<{ status: string; country?: string }>('/chef/onboarding/status'),
    enabled: false,
  });
  const status = reviewQuery.data?.data;
  const reviewing = status?.status === 'pending_review' || status?.status === 'submitted';
  const marketState = useKitchenMarketState(!reviewing);
  const { data: docs, isLoading } = docsQuery;
  const market = reviewing && status.country ? getMarket(status.country) : marketState.market;
  const isError = docsQuery.isError || (reviewing ? !status.country : marketState.isError);
  const refetch = () => {
    void docsQuery.refetch();
    if (reviewing) void reviewQuery.refetch();
    else marketState.refetch();
  };
  const upload = useUploadDocument();
  const { show: showToast } = useToast();
  const [busyKey, setBusyKey] = useState<string | null>(null);
  // When a doc that carries an expiry is uploaded, we hold the picked file
  // here and ask for the expiry date before submitting.
  const [expiryPrompt, setExpiryPrompt] = useState<{
    target: UploadTarget;
    uri: string;
    mimeType: string;
    filename: string;
    prefilled?: boolean;
  } | null>(null);
  const [expiryText, setExpiryText] = useState('');

  const onFile = docs ?? [];
  // What onboarding wanted but never got. Drives the "still needed" section.
  const missing = (market ? expectedDocs(market) : []).filter((e) => !onFile.some((d) => d.type === e.type));

  // Submit an upload (optionally with an expiry date) + surface the result.
  async function submitUpload(
    target: UploadTarget,
    uri: string,
    mimeType: string,
    filename: string,
    expiryDate?: string,
  ): Promise<void> {
    setBusyKey(target.key);
    try {
      await upload.mutateAsync({ target, uri, mimeType, filename, expiryDate });
      showToast({
        message: `${describeDocumentType(target.type)} ${
          target.mode === 'add' ? 'uploaded' : 're-uploaded'
        } for verification.`,
        tone: 'success',
      });
    } catch (err: unknown) {
      const msg =
        (err as { response?: { data?: { error?: string } } } | null)?.response?.data?.error ??
        (err instanceof Error ? err.message : 'Upload failed.');
      showToast({ message: msg, tone: 'error' });
    } finally {
      setBusyKey(null);
    }
  }

  // Confirm the entered expiry date and submit the held file.
  function confirmExpiry(): void {
    if (!expiryPrompt) return;
    const iso = expiryToISO(expiryText);
    if (!iso) {
      showToast({
        message: 'Enter a valid future date (DD / MM / YYYY).',
        tone: 'error',
      });
      return;
    }
    const p = expiryPrompt;
    setExpiryPrompt(null);
    void submitUpload(p.target, p.uri, p.mimeType, p.filename, iso);
  }

  async function pickAndUpload(
    target: UploadTarget,
    source: 'camera' | 'gallery' | 'pdf',
  ): Promise<void> {
    setBusyKey(target.key);
    try {
      let uri = '';
      let mimeType = '';
      let filename = '';

      if (source === 'camera') {
        const perm = await ImagePicker.requestCameraPermissionsAsync();
        if (!perm.granted) {
          showToast({ message: 'Camera permission denied.', tone: 'error' });
          return;
        }
        const result = await ImagePicker.launchCameraAsync({
          mediaTypes: ['images'],
          quality: 0.85,
          allowsEditing: true,
        });
        if (result.canceled || !result.assets[0]) return;
        uri = result.assets[0].uri;
        mimeType = 'image/jpeg';
        filename = uri.split('/').pop() ?? 'document.jpg';
      } else if (source === 'gallery') {
        const perm = await ImagePicker.requestMediaLibraryPermissionsAsync();
        if (!perm.granted) {
          showToast({ message: 'Gallery permission denied.', tone: 'error' });
          return;
        }
        const result = await ImagePicker.launchImageLibraryAsync({
          mediaTypes: ['images'],
          quality: 0.85,
          allowsEditing: true,
        });
        if (result.canceled || !result.assets[0]) return;
        uri = result.assets[0].uri;
        mimeType = 'image/jpeg';
        filename = uri.split('/').pop() ?? 'document.jpg';
      } else {
        const result = await DocumentPicker.getDocumentAsync({
          type: ['application/pdf'],
          copyToCacheDirectory: true,
        });
        if (result.canceled || !result.assets[0]) return;
        uri = result.assets[0].uri;
        mimeType = 'application/pdf';
        filename = result.assets[0].name ?? 'document.pdf';
      }

      // Docs that carry an expiry (e.g. FSSAI) need a fresh expiry date —
      // collect it before submitting so the new file isn't saved with the
      // stale date. Everything else submits immediately.
      const carriesExpiry =
        target.type === 'fssai_license' ||
        target.type === 'food_safety_cert' ||
        (target.mode === 'replace' && target.expiryDate != null);
      if (carriesExpiry) {
        // Try OCR on image uploads to pre-fill the expiry — best-effort, the
        // chef always confirms/edits. Skip for PDFs.
        let detected = '';
        let wasDetected = false;
        if (mimeType.startsWith('image/')) {
          showToast({ message: 'Reading your document…', tone: 'info' });
          try {
            const ocr = await ocrDocument(uri, mimeType);
            if (ocr.expiryDate && /^\d{4}-\d{2}-\d{2}$/.test(ocr.expiryDate)) {
              const [y, m, d] = ocr.expiryDate.split('-');
              detected = formatExpiryInput(`${d}${m}${y}`);
              wasDetected = true;
            }
          } catch {
            // OCR is best-effort — fall through to manual entry.
          }
        }
        setExpiryText(detected);
        setExpiryPrompt({ target, uri, mimeType, filename, prefilled: wasDetected });
        return;
      }
      await submitUpload(target, uri, mimeType, filename);
    } catch (err: unknown) {
      const msg =
        (err as { response?: { data?: { error?: string } } } | null)?.response?.data?.error ??
        (err instanceof Error ? err.message : 'Upload failed.');
      showToast({ message: msg, tone: 'error' });
    } finally {
      setBusyKey(null);
    }
  }

  function openSourceSheet(target: UploadTarget): void {
    const photoOnly = isPhotoDoc(target.type);
    const options = photoOnly
      ? ['Take photo', 'Choose from gallery', 'Cancel']
      : ['Take photo', 'Choose from gallery', 'Pick PDF', 'Cancel'];
    const cancelIndex = options.length - 1;

    if (Platform.OS === 'ios') {
      ActionSheetIOS.showActionSheetWithOptions(
        { options, cancelButtonIndex: cancelIndex },
        (index) => {
          if (index === 0) pickAndUpload(target, 'camera');
          else if (index === 1) pickAndUpload(target, 'gallery');
          else if (!photoOnly && index === 2) pickAndUpload(target, 'pdf');
        },
      );
      return;
    }
    const title = target.mode === 'add' ? 'Upload document' : 'Replace document';
    showAlert(title, `Pick a file for ${describeDocumentType(target.type)}.`, [
      { text: 'Camera', onPress: () => pickAndUpload(target, 'camera') },
      { text: 'Gallery', onPress: () => pickAndUpload(target, 'gallery') },
      ...(photoOnly ? [] : [{ text: 'PDF', onPress: () => pickAndUpload(target, 'pdf') }]),
      { text: 'Cancel', style: 'cancel' as const },
    ]);
  }

  return (
    <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
      <View style={styles.commandBar}>
        <Pressable
          onPress={() => router.canGoBack() ? router.back() : router.replace('/(tabs)')}
          hitSlop={8}
          accessibilityRole="button"
          accessibilityLabel="Back"
          android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
        >
          {({ pressed }) => (
            <View style={pressed && Platform.OS === 'ios' ? { opacity: 0.6 } : undefined}>
              <ChevronLeft size={26} color={theme.colors.ink.DEFAULT} strokeWidth={1.75} />
            </View>
          )}
        </Pressable>
        <Text style={styles.commandTitle}>Documents</Text>
      </View>

      {isLoading ? (
        <View style={styles.skeletonStack}>
          <Skeleton height={16} style={{ width: '80%', marginBottom: theme.spacing[4] }} />
          <Skeleton height={56} style={{ marginBottom: 1 }} />
          <Skeleton height={56} style={{ marginBottom: 1 }} />
          <Skeleton height={56} />
        </View>
      ) : isError ? (
        <EmptyState
          title="Couldn't load your documents"
          body="Check your connection and try again."
          ctaLabel="Retry"
          onCtaPress={() => refetch()}
        />
      ) : (
        <KeyboardAwareScrollView style={styles.scroll} contentContainerStyle={styles.scrollContent}>
          <Text style={styles.helperText}>
            {onFile.length === 0
              ? 'Add the required documents below. Each upload goes to the review team automatically.'
              : 'Add anything still missing, or re-upload an expiring document. The new file goes back to admins for verification.'}
          </Text>

          {missing.length > 0 ? (
            <>
              <Text style={styles.sectionLabel}>STILL NEEDED</Text>
              <View style={styles.sectionGroup}>
                {missing.map((item, idx) => {
                  const key = `add:${item.type}`;
                  const isBusy = busyKey === key;
                  return (
                    <View
                      key={item.type}
                      style={[styles.row, idx !== missing.length - 1 && styles.rowBorderBottom]}
                    >
                      <View style={styles.rowMain}>
                        <Text style={styles.rowTitle}>{describeDocumentType(item.type)}</Text>
                        <Text style={styles.rowExpiry}>{item.why}</Text>
                      </View>
                      <Pressable
                        onPress={() => openSourceSheet({ mode: 'add', key, type: item.type })}
                        disabled={isBusy}
                        accessibilityRole="button"
                        accessibilityLabel={`Upload ${describeDocumentType(item.type)}`}
                        android_ripple={
                          isBusy
                            ? undefined
                            : { color: `${theme.colors.paper}30`, borderless: false }
                        }
                      >
                        {({ pressed }) => (
                          <View
                            style={[
                              styles.replaceBtn,
                              pressed && Platform.OS === 'ios' && { opacity: 0.85 },
                              isBusy && { opacity: 0.5 },
                            ]}
                          >
                            <Text style={styles.replaceLabel}>
                              {isBusy ? 'Uploading…' : 'Upload'}
                            </Text>
                          </View>
                        )}
                      </Pressable>
                    </View>
                  );
                })}
              </View>
            </>
          ) : null}

          {/* A chef with no FSSAI licence cannot upload one. This is where they
              hit that wall, so it is where the offer belongs. The card hides
              itself once a licence is on file. */}
          {!reviewing && market?.code === 'IN' && (
            <View style={styles.offerSlot}>
              <FssaiOfferCard />
            </View>
          )}

          {onFile.length > 0 ? (
            <Text style={styles.sectionLabel}>ON FILE</Text>
          ) : null}
          <View style={styles.sectionGroup}>
            {onFile.map((doc, idx) => {
              const hint = expiryHint(doc);
              const isBusy = busyKey === doc.id;
              const isLast = idx === onFile.length - 1;
              return (
                <View
                  key={doc.id}
                  style={[styles.row, !isLast && styles.rowBorderBottom]}
                >
                  <View style={styles.rowMain}>
                    <Text style={styles.rowTitle}>{describeDocumentType(doc.type)}</Text>
                    <View style={styles.rowMeta}>
                      <StatusBadge status={doc.status} />
                      {hint && (
                        <Text
                          style={[
                            styles.rowExpiry,
                            hint.isUrgent && styles.rowExpiryUrgent,
                          ]}
                        >
                          {hint.text}
                        </Text>
                      )}
                    </View>
                    {doc.rejectionReason ? (
                      <Text style={styles.rowReject}>
                        Reason: {doc.rejectionReason}
                      </Text>
                    ) : null}
                  </View>
                  <Pressable
                    onPress={() => openSourceSheet(targetForDoc(doc))}
                    disabled={isBusy}
                    accessibilityRole="button"
                    accessibilityLabel={`Replace ${describeDocumentType(doc.type)}`}
                    android_ripple={
                      isBusy ? undefined : { color: `${theme.colors.paper}30`, borderless: false }
                    }
                  >
                    {({ pressed }) => (
                      <View
                        style={[
                          styles.replaceBtn,
                          pressed && Platform.OS === 'ios' && { opacity: 0.85 },
                          isBusy && { opacity: 0.5 },
                        ]}
                      >
                        <Text style={styles.replaceLabel}>
                          {isBusy ? 'Uploading…' : 'Replace'}
                        </Text>
                      </View>
                    )}
                  </Pressable>
                </View>
              );
            })}
          </View>
        </KeyboardAwareScrollView>
      )}

      <Modal
        visible={expiryPrompt !== null}
        transparent
        animationType="fade"
        onRequestClose={() => setExpiryPrompt(null)}
      >
        <KeyboardAvoidingView behavior="padding" style={styles.modalBackdrop}>
          <View style={styles.modalCard}>
            <Text style={styles.modalTitle}>New expiry date</Text>
            <Text style={styles.modalBody}>
              {expiryPrompt?.prefilled
                ? 'We read this from your document — please check it matches the date printed on it.'
                : expiryPrompt
                  ? `Enter the expiry date printed on your new ${describeDocumentType(
                      expiryPrompt.target.type,
                    )}.`
                  : ''}
            </Text>
            <TextInput
              value={expiryText}
              onChangeText={(t) => setExpiryText(formatExpiryInput(t))}
              placeholder="DD / MM / YYYY"
              placeholderTextColor={theme.colors.ink.muted}
              keyboardType="number-pad"
              style={styles.modalInput}
              maxLength={14}
              autoFocus
            />
            <View style={styles.modalActions}>
              <Pressable
                onPress={() => setExpiryPrompt(null)}
                accessibilityRole="button"
                accessibilityLabel="Cancel"
                android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
              >
                {({ pressed }) => (
                  <View
                    style={[
                      styles.modalBtnGhost,
                      pressed && Platform.OS === 'ios' && { opacity: 0.7 },
                    ]}
                  >
                    <Text style={styles.modalBtnGhostLabel}>Cancel</Text>
                  </View>
                )}
              </Pressable>
              <Pressable
                onPress={confirmExpiry}
                accessibilityRole="button"
                accessibilityLabel="Confirm and upload"
                android_ripple={{ color: `${theme.colors.paper}30`, borderless: false }}
              >
                {({ pressed }) => (
                  <View
                    style={[
                      styles.modalBtn,
                      pressed && Platform.OS === 'ios' && { opacity: 0.85 },
                    ]}
                  >
                    <Text style={styles.modalBtnLabel}>Confirm & upload</Text>
                  </View>
                )}
              </Pressable>
            </View>
          </View>
        </KeyboardAvoidingView>
      </Modal>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.paper },

  // Expiry-date prompt modal
  modalBackdrop: {
    flex: 1,
    backgroundColor: 'rgba(14,14,12,0.45)',
    justifyContent: 'center',
    paddingHorizontal: theme.spacing[6],
  },
  modalCard: {
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.lg,
    padding: theme.spacing[5],
    gap: theme.spacing[3],
    ...theme.shadow[3],
  },
  modalTitle: {
    fontFamily: 'Geist-Bold',
    fontSize: 20,
    color: theme.colors.ink.DEFAULT,
    letterSpacing: -0.2,
  },
  modalBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    lineHeight: 20,
    color: theme.colors.ink.soft,
  },
  modalInput: {
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.DEFAULT,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    fontFamily: 'Inter',
    fontSize: 18,
    letterSpacing: 1,
    color: theme.colors.ink.DEFAULT,
  },
  modalActions: {
    flexDirection: 'row',
    justifyContent: 'flex-end',
    alignItems: 'center',
    gap: theme.spacing[2],
    marginTop: theme.spacing[1],
  },
  modalBtn: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.DEFAULT,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    minHeight: 44,
    justifyContent: 'center',
  },
  modalBtnLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.paper,
  },
  modalBtnGhost: {
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    minHeight: 44,
    justifyContent: 'center',
  },
  modalBtnGhostLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
  },
  commandBar: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[3],
    paddingBottom: theme.spacing[3],
    gap: theme.spacing[2],
  },
  commandTitle: {
    fontFamily: 'Geist-Bold',
    fontSize: 28,
    lineHeight: 32,
    letterSpacing: -0.3,
    color: theme.colors.ink.DEFAULT,
  },

  scroll: { flex: 1 },
  scrollContent: {
    paddingHorizontal: theme.spacing[4],
    paddingBottom: theme.spacing[10],
  },
  skeletonStack: {
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[1],
  },

  helperText: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.muted,
    lineHeight: 20,
    paddingBottom: theme.spacing[4],
  },

  sectionLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 0.6,
    color: theme.colors.ink.soft,
    paddingBottom: theme.spacing[2],
  },

  offerSlot: { paddingVertical: theme.spacing[4] },

  sectionGroup: {
    borderTopWidth: StyleSheet.hairlineWidth,
    borderBottomWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
  },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingVertical: theme.spacing[3],
    gap: theme.spacing[3],
    minHeight: 56,
  },
  rowBorderBottom: {
    borderBottomWidth: StyleSheet.hairlineWidth,
    borderBottomColor: theme.colors.mist.DEFAULT,
  },
  rowMain: { flex: 1, gap: 4 },
  rowTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
  },
  rowMeta: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[2],
    marginTop: 2,
    flexWrap: 'wrap',
  },
  rowExpiry: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
  },
  rowExpiryUrgent: {
    color: theme.colors.destructive.DEFAULT,
    fontFamily: 'Inter-SemiBold',
  },
  rowReject: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    marginTop: 4,
    fontStyle: 'italic',
  },

  badge: {
    paddingHorizontal: theme.spacing[2],
    paddingVertical: 3,
    borderRadius: theme.radius.full,
  },
  badgeText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 11,
    letterSpacing: 0.5,
  },

  replaceBtn: {
    backgroundColor: theme.colors.ink.DEFAULT,
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[2],
    borderRadius: 6,
  },
  replaceLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.paper,
  },
});
