import { useState } from 'react';
import { ActivityIndicator, Pressable, StyleSheet, Text, TextInput, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { router } from 'expo-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getServerErrorMessage } from '@homechef/mobile-shared/api';
import { KeyboardAwareScrollView, useToast } from '@homechef/mobile-shared/ui';
import { theme } from '@homechef/mobile-shared/theme';
import { api } from '../lib/api';
import {
  editableProfile, profileError, profileFields, type ApplicationReview, type ReviewProfile,
} from '../../../packages/chef-assist/review-profile';

function back() {
  if (router.canGoBack()) router.back();
  else router.replace('/(tabs)');
}

export default function ApplicationProfile() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['chef', 'onboarding', 'status'],
    queryFn: () => api.get<ApplicationReview>('/chef/onboarding/status'),
  });
  const application = data?.data;
  return (
    <SafeAreaView style={styles.root}>
      <Pressable accessibilityRole="button" onPress={back} style={styles.back}>
        <Text style={styles.label}>‹  Application status</Text>
      </Pressable>
      {isLoading ? <ActivityIndicator /> : application?.profile && application.country && application.status === 'pending_review' ? (
        <Editor key={application.chefId} profile={application.profile} country={application.country} />
      ) : (
        <Pressable accessibilityRole="button" onPress={() => void refetch()} style={styles.back}>
          <Text>Profile unavailable. Tap to refresh.</Text>
        </Pressable>
      )}
    </SafeAreaView>
  );
}

function Editor({ profile, country }: { profile: ReviewProfile; country: string }) {
  const [draft, setDraft] = useState(() => editableProfile(profile));
  const [error, setError] = useState('');
  const client = useQueryClient();
  const toast = useToast();
  const save = useMutation({
    mutationFn: () => api.put('/chef/onboarding/profile', draft),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['chef', 'onboarding', 'status'] });
      toast.show({ message: 'Kitchen profile updated.', tone: 'success' });
      back();
    },
    onError: (err) => setError(getServerErrorMessage(err, 'Could not save. Please try again.')),
  });
  return (
    <KeyboardAwareScrollView contentContainerStyle={styles.content}>
      <Text style={styles.title}>Edit kitchen profile</Text>
      <Text>Changes update your existing application. Your place in review stays the same.</Text>
      {profileFields.map(([key, label, , max]) => (
        <View key={key} style={styles.field}>
          <Text style={styles.label}>{label}</Text>
          <TextInput
            accessibilityLabel={label}
            editable={!save.isPending}
            value={draft[key]}
            onChangeText={text => setDraft(prev => ({ ...prev, [key]: text }))}
            multiline={key === 'description'}
            keyboardType={key === 'postalCode' ? 'number-pad' : 'default'}
            maxLength={max}
            style={[styles.input, key === 'description' && styles.description]}
          />
          {key === 'description' && <Text>{draft.description.length} / 500 characters · minimum 50</Text>}
        </View>
      ))}
      {!!error && <Text accessibilityRole="alert" style={styles.error}>{error}</Text>}
      <Pressable
        accessibilityRole="button"
        disabled={save.isPending}
        style={styles.save}
        onPress={() => {
          const message = profileError(draft, country);
          setError(message);
          if (!message) save.mutate();
        }}
      >
        <Text style={styles.saveText}>{save.isPending ? 'Saving…' : 'Save changes'}</Text>
      </Pressable>
    </KeyboardAwareScrollView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.paper },
  back: { padding: 16 },
  content: { padding: 16, gap: 18, paddingBottom: 48 },
  field: { gap: 6 },
  title: { fontSize: 25, fontFamily: 'Geist-Bold' },
  label: { fontSize: 16, fontFamily: 'Inter-SemiBold' },
  input: { borderWidth: 1, borderColor: theme.colors.mist.DEFAULT, padding: 12, borderRadius: 10, fontSize: 16, minHeight: 48 },
  description: { minHeight: 120, textAlignVertical: 'top' },
  error: { color: theme.colors.destructive.DEFAULT },
  save: { borderRadius: 12, padding: 16, backgroundColor: theme.colors.ink.DEFAULT },
  saveText: { textAlign: 'center', color: theme.colors.paper, fontFamily: 'Inter-SemiBold', fontSize: 16 },
});
