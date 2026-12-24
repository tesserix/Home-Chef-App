import { useEffect, useState } from 'react';
import { ActivityIndicator, Button, Modal, ScrollView, Switch, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { Image } from 'expo-image';
import { File, Paths } from 'expo-file-system';
import { multipartConfig } from '@homechef/mobile-shared/api';
import { theme } from '@homechef/mobile-shared/theme';
import { api } from '../../lib/api';
import { advice, type Suggestion } from '../../../../packages/chef-assist/menu';

export function DishReview({
  uri,
  canFill,
  finish,
}: {
  uri: string;
  canFill: boolean;
  finish: (photo?: string, draft?: Suggestion) => void;
}) {
  const [draft, setDraft] = useState<Suggestion | null>();
  const [useText, setUseText] = useState(false);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const abort = new AbortController();
    const timer = setTimeout(() => {
      const form = new FormData();
      form.append('file', { uri, name: 'dish.jpg', type: 'image/jpeg' } as unknown as Blob);
      api
        .post<Suggestion>('/chef/menu/photo-review', form, {
          ...multipartConfig(),
          signal: abort.signal,
          timeout: 20000,
        })
        .then((r) => setDraft(r.data))
        .catch(() => setDraft(null));
    }, 0);
    return () => {
      clearTimeout(timer);
      abort.abort();
    };
  }, [uri]);
  const selected = useText && canFill && draft ? draft : undefined;
  const enhanced = draft?.jpeg;
  function accept() {
    if (!enhanced) return;
    try {
      const file = new File(Paths.cache, 'dish-' + Date.now() + '.jpg');
      file.create();
      file.write(enhanced, { encoding: 'base64' });
      finish(file.uri, selected);
    } catch {
      setFailed(true);
    }
  }
  return (
    <Modal visible animationType="slide" onRequestClose={() => finish()}>
      <SafeAreaView style={{ flex: 1, backgroundColor: theme.colors.bone }}>
        <ScrollView contentContainerStyle={{ padding: 20, gap: 14 }}>
          <Text accessibilityRole="header" style={{ fontSize: 22, fontWeight: '600' }}>
            Review your dish
          </Text>
          {draft === undefined && <ActivityIndicator />}
          <Text accessibilityLiveRegion="polite">
            {draft === undefined
              ? 'Checking lighting and drafting dish details…'
              : draft
                ? advice[draft.fix]
                : 'Photo check unavailable. You can still keep your original.'}
          </Text>
          <Text>Original</Text>
          <Image source={{ uri }} contentFit="contain" style={{ height: 175 }} />
          {enhanced && (
            <>
              <Text>Adjusted</Text>
              <Image
                cachePolicy="none"
                source={{ uri: 'data:image/jpeg;base64,' + enhanced }}
                contentFit="contain"
                style={{ height: 175 }}
              />
            </>
          )}
          {draft && canFill && !!(draft.name || draft.description) && (
            <>
              <Text style={{ fontWeight: '600' }}>{draft.name}</Text>
              <Text>{draft.description}</Text>
              <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
                <Switch
                  accessibilityLabel="Fill empty fields with draft"
                  value={useText}
                  onValueChange={setUseText}
                />
                <Text style={{ flex: 1 }}>
                  Fill empty fields with this draft. Verify it before saving.
                </Text>
              </View>
            </>
          )}
          {failed && <Text>Couldn’t prepare this edit. Try again or keep the original.</Text>}
          {enhanced && <Button title="Use adjusted photo" onPress={accept} />}
          <Button title="Keep original" onPress={() => finish(uri, selected)} />
          <Button title="Remove photo" onPress={() => finish()} />
        </ScrollView>
      </SafeAreaView>
    </Modal>
  );
}
