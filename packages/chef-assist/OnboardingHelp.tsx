import { useEffect, useRef, useState } from 'react';
import { Pressable, StyleSheet, Text, View, Keyboard } from 'react-native';
import { choices, kitchenStarter, validDraft, uniqueTags, type Context, type Draft } from './onboarding';

type Props = {
  input: Context;
  request: (body: Context, signal: AbortSignal) => Promise<Draft>;
  label: string;
  selected?: string[];
  allowed?: readonly string[];
  pick?: (tag: string) => void;
  apply?: (text: string) => void;
  current?: string;
  hindi?: boolean;
};
function Action({
  label,
  onPress,
  disabled = false,
}: {
  label: string;
  onPress: () => void;
  disabled?: boolean;
}) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled }}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [
        styles.button,
        (disabled || pressed) && { opacity: 0.5 },
      ]}
    >
      <Text style={styles.label}>{label}</Text>
    </Pressable>
  );
}
export function OnboardingHelp({
  input,
  request,
  label,
  selected = [],
  allowed,
  pick,
  apply,
  current,
  hindi,
}: Props) {
  const [draft, setDraft] = useState<Draft>();
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  const pending = useRef<AbortController | null>(null);
  const context = JSON.stringify(choices(input));
  const kitchen = ['kitchen', 'bakery', 'mixed'].includes(input.vertical);
  const empty = !input.option && !input.cuisines?.length;
  useEffect(() => {
    setDraft(undefined);
    setNotice('');
    setBusy(false);
    return () => {
      pending.current?.abort();
      pending.current = null;
    };
  }, [context]);
  async function ask() {
    if (pending.current) return;
    Keyboard.dismiss();
    if (empty) {
      setNotice(hindi ? 'ऊपर व्यंजन शैली चुनें और फिर कोशिश करें।' : 'Select a cuisine above, then tap Draft with AI again.');
      return;
    }
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setDraft(undefined);
    setNotice(kitchen ? (hindi ? 'परिचय तैयार हो रहा है…' : 'Drafting your introduction…') : '');
    try {
      const result = await request(choices(input), controller.signal);
      if (controller.signal.aborted) return;
      if (!validDraft(result, kitchen)) throw new Error('Invalid suggestion');
      setNotice('');
      setDraft(result);
    } catch (e) {
      if (controller.signal.aborted) return;
      const limited =
        (e as { response?: { status: number } })?.response?.status === 429;
      if (kitchen) {
        setDraft(kitchenStarter(input.cuisines ?? [], hindi));
        setNotice(hindi ? 'AI उपलब्ध नहीं है। यह एक सामान्य नमूना है।' :
          (limited ? 'AI limit reached. ' : 'AI unavailable. ') + 'Here’s a basic template you can edit.');
        return;
      }
      setNotice(
        limited
          ? hindi
            ? 'सीमा पूरी हुई। बाद में कोशिश करें।'
            : 'AI limit reached. Try later or continue manually.'
          : hindi
            ? 'अभी सुझाव उपलब्ध नहीं हैं।'
            : 'Suggestions unavailable. You can continue manually.',
      );
    } finally {
      if (!controller.signal.aborted) {
        pending.current = null;
        setBusy(false);
      }
    }
  }
  const tags = uniqueTags(draft?.tags ?? [], selected, allowed);
  return (
    <View style={styles.panel}>
      <View style={styles.row}>
        <Action
          label={
            busy
              ? hindi
                ? 'लिख रहे हैं…'
                : 'Working…'
              : draft
                ? hindi
                  ? 'फिर सुझाएँ'
                  : 'Try again'
                : label
          }
          disabled={busy || (empty && !kitchen)}
          onPress={ask}
        />
        {draft && (
          <Action
            label={hindi ? 'हटाएँ' : 'Dismiss'}
            onPress={() => {
              pending.current?.abort();
              pending.current = null;
              setBusy(false);
              setDraft(undefined);
              setNotice('');
            }}
          />
        )}
      </View>
      {notice ? null : empty ? (
        <Text style={styles.hint}>
          {hindi
            ? 'पहले कोई व्यंजन शैली चुनें।'
            : 'Choose a cuisine to get suggestions.'}
        </Text>
      ) : (
        !draft && (
          <Text style={styles.hint}>
            {input.option
              ? 'Only the selected type is shared with AI.'
              : hindi
                ? 'सिर्फ चुनी हुई श्रेणियाँ AI को भेजी जाती हैं।'
                : 'Only selected categories are shared with AI.'}
          </Text>
        )
      )}
      {!!notice && (
        <Text accessibilityLiveRegion="polite" style={styles.hint}>
          {notice}
        </Text>
      )}
      {draft && (
        <>
          <Text style={styles.body} accessibilityLiveRegion="polite">
            {draft.description}
          </Text>
          {apply && current !== draft.description && (
            <View style={styles.row}>
              <Action
                disabled={busy}
                label={
                  hindi
                    ? 'मसौदा इस्तेमाल करें'
                    : current
                      ? 'Replace description'
                      : 'Use draft'
                }
                onPress={() => apply(draft.description)}
              />
            </View>
          )}
          {pick && tags.length > 0 && (
            <>
              <Text style={styles.hint}>
                {apply
                  ? hindi
                    ? 'केवल अपने व्यंजन चुनें'
                    : 'Add only dishes you offer'
                  : input.vertical === 'staff'
                    ? 'Choose a title to edit'
                    : 'Tap to add a preference'}
              </Text>
              <View style={styles.row}>
                {tags.map((tag) => (
                  <Action
                    label={'+ ' + tag}
                    key={tag}
                    onPress={() => pick(tag)}
                  />
                ))}
              </View>
            </>
          )}
        </>
      )}
    </View>
  );
}
const styles = StyleSheet.create({
  panel: {
    gap: 8,
    marginVertical: 10,
    padding: 12,
    borderRadius: 14,
    backgroundColor: '#F7F6F2',
  },
  row: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  button: {
    minHeight: 44,
    justifyContent: 'center',
    borderWidth: 1,
    borderColor: '#C9CBC1',
    backgroundColor: '#FFFFFF',
    borderRadius: 22,
    paddingHorizontal: 14,
    paddingVertical: 8,
  },
  label: { fontWeight: '600', fontSize: 14, color: '#1F352C' },
  hint: { fontSize: 13, lineHeight: 18, color: '#505550' },
  body: { fontSize: 16, lineHeight: 23, color: '#171916' },
});
