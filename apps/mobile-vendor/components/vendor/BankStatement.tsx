import { useState } from 'react';
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from 'react-native';
import * as ImagePicker from 'expo-image-picker';
import * as DocumentPicker from 'expo-document-picker';
import { CheckCircle, FileText, Image as ImageIcon } from 'lucide-react-native';
import { useToast } from '@homechef/mobile-shared/ui';
import { theme } from '@homechef/mobile-shared/theme';
import { getServerErrorMessage, multipartConfig } from '@homechef/mobile-shared/api';
import { api } from '../../lib/api';

export function BankStatement() {
  const { show: showToast } = useToast();
  // Optional last-3-months bank statement — speeds up payout verification.
  const [statementUploaded, setStatementUploaded] = useState(false);
  const [statementUploading, setStatementUploading] = useState(false);

  async function uploadStatement(uri: string, mimeType: string, name: string): Promise<void> {
    setStatementUploading(true);
    try {
      const form = new FormData();
      form.append('type', 'bank_statement');
      form.append('file', { uri, name, type: mimeType } as unknown as Blob);
      await api.post('/chef/documents', form, multipartConfig());
      setStatementUploaded(true);
      showToast({ message: 'Bank statement uploaded', tone: 'success' });
    } catch (err: unknown) {
      showToast({
        message: getServerErrorMessage(err, 'Could not upload the statement'),
        tone: 'error',
      });
    } finally {
      setStatementUploading(false);
    }
  }

  async function pickStatementImage(): Promise<void> {
    const permission = await ImagePicker.requestMediaLibraryPermissionsAsync();
    if (!permission.granted) return;
    const result = await ImagePicker.launchImageLibraryAsync({ mediaTypes: ['images'], quality: 0.85 });
    if (!result.canceled && result.assets[0]) {
      await uploadStatement(result.assets[0].uri, 'image/jpeg', result.assets[0].uri.split('/').pop() ?? 'statement.jpg');
    }
  }

  async function pickStatementPdf(): Promise<void> {
    const result = await DocumentPicker.getDocumentAsync({ type: ['application/pdf'], copyToCacheDirectory: true });
    if (!result.canceled && result.assets[0]) {
      await uploadStatement(result.assets[0].uri, 'application/pdf', result.assets[0].name ?? 'statement.pdf');
    }
  }

  return (
      <View style={styles.statementCard}>
        <View style={styles.statementHeader}>
          <Text style={styles.statementTitle}>Bank statement (optional)</Text>
          {statementUploaded ? (
            <CheckCircle size={16} color={theme.colors.success.DEFAULT} strokeWidth={2} />
          ) : null}
        </View>
        <Text style={styles.statementHint}>
          Last 3 months, matching this account — speeds up payout verification. Stored privately;
          only our verification team can open it.
        </Text>
        {statementUploading ? (
          <ActivityIndicator size="small" color={theme.colors.ink.DEFAULT} style={styles.statementSpinner} />
        ) : (
          <View style={styles.statementActions}>
            <Pressable
              onPress={pickStatementImage}
              accessibilityRole="button"
              style={styles.statementBtn}
            >
              <ImageIcon size={15} color={theme.colors.ink.soft} strokeWidth={2} />
              <Text style={styles.statementBtnLabel}>Gallery</Text>
            </Pressable>
            <Pressable
              onPress={pickStatementPdf}
              accessibilityRole="button"
              style={styles.statementBtn}
            >
              <FileText size={15} color={theme.colors.ink.soft} strokeWidth={2} />
              <Text style={styles.statementBtnLabel}>PDF</Text>
            </Pressable>
          </View>
        )}
      </View>

  );
}

const styles = StyleSheet.create({
  statementCard: {
    borderWidth: 1,
    borderColor: theme.colors.mist.DEFAULT,
    borderRadius: theme.radius.md,
    padding: theme.spacing[4],
    marginTop: theme.spacing[4],
  },
  statementHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    marginBottom: 2,
  },
  statementTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
  },
  statementHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.label.size,
    lineHeight: theme.typography.size.label.size * 1.45,
    color: theme.colors.ink.soft,
    marginBottom: theme.spacing[3],
  },
  statementSpinner: { alignSelf: 'flex-start' },
  statementActions: { flexDirection: 'row', gap: theme.spacing[2] },
  statementBtn: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[1],
    borderWidth: 1,
    borderColor: theme.colors.mist.strong,
    borderRadius: theme.radius.DEFAULT,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[2],
    minHeight: 40,
  },
  statementBtnLabel: {
    fontFamily: 'Inter-Medium',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
  },

});
