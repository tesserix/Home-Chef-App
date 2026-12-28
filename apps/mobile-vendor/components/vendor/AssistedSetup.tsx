import { useEffect, useState } from 'react';
import { ActivityIndicator, Image, Modal, Pressable, Share, ScrollView, StyleSheet, Text, TextInput, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import * as Picker from 'expo-image-picker';
import { manipulateAsync, SaveFormat } from 'expo-image-manipulator';
import { multipartConfig } from '@homechef/mobile-shared/api';
import { theme } from '@homechef/mobile-shared/theme';
import { consent, days, delegationTerms, details, endpoint, grantSummary, hoursFor, retention, week, type Docket } from '../../../../packages/chef-assist/docket';
import { useDocket, type Transport } from '../../../../packages/chef-assist/useDocket';
import { api } from '../../lib/api';
import { useVendorOnboardingStore } from '../../store/onboarding-store';

const portal = process.env.EXPO_PUBLIC_API_URL?.includes("dev.fe3dr.com")
  ? "https://vendors.dev.fe3dr.com" : "https://vendors.fe3dr.com";
const client: Transport = {
  read: async () => (await api.get<Docket>(endpoint)).data,
  post: async (path, body) => (await api.post<Docket>(path, body)).data,
  upload: async (path, data) => (await api.post<Docket>(path, data, multipartConfig())).data,
};

async function pick(limit: number) {
  const result = await Picker.launchImageLibraryAsync({
    mediaTypes: ['images'], allowsMultipleSelection: true, selectionLimit: limit,
  });
  if (result.canceled) return [];
  const files: FormData[] = [];
  for (const asset of result.assets) {
    const resize = asset.width >= asset.height ? { width: Math.min(asset.width, 1200) } : { height: Math.min(asset.height, 1200) };
    const photo = await manipulateAsync(asset.uri, [{ resize }], { compress: 0.82, format: SaveFormat.JPEG });
    const form = new FormData();
    form.append('file', { uri: photo.uri, name: 'dish.jpg', type: 'image/jpeg' } as unknown as Blob);
    files.push(form);
  }
  return files;
}

function Photo({ id }: { id: string }) {
  const [uri, setUri] = useState('');
  useEffect(() => {
    let active = true;
    api.get<{ jpeg: string }>(endpoint + '/photos/' + id + '?format=json').then(r => {
      if (active) setUri('data:image/jpeg;base64,' + r.data.jpeg);
    }).catch(() => setUri(''));
    return () => { active = false; };
  }, [id]);
  return uri ? <Image accessibilityLabel="Dish preview" source={{ uri }} style={s.photo} /> : <Text>Photo</Text>;
}

export function AssistedSetup({ currency, refresh, pending = false }: { currency: string; pending?: boolean; refresh?: () => void }) {
  const a = useDocket(client, refresh, currency);
  const { record, item, fields } = a;
  if (!a.visible || !record) return null;
  const finished = record.state === 'finished';
  const locked = a.running || finished || a.delegated;
  const button = (label: string, press: () => void, primary = false, disabled = false) => (
    <Pressable accessibilityRole="button" disabled={a.busy || disabled} onPress={press}
      style={[s.button, primary && s.primary, (disabled || a.busy) && s.dim]}>
      <Text style={[s.label, primary && s.inverse]}>{label}</Text>
    </Pressable>
  );
  function apply(text: string) {
    const store = useVendorOnboardingStore.getState();
    const plan = a.record!.plan;
    const hours = hoursFor(plan);
    store.updateKitchenDetails({
      description: store.kitchenDetails.description.trim() ? store.kitchenDetails.description : text,
      businessName: store.kitchenDetails.businessName.trim() ? store.kitchenDetails.businessName : plan.kitchen,
    });
    if (hours) store.updateOperations({ operatingHours: Object.fromEntries(week.map(day => [day, {
      open: plan.open, close: plan.close, closed: !hours[day],
    }])) });
    a.setOpen(false);
  }
  return <View style={s.wrap}>
    {button(a.delegated ? "Manage menu permission" : refresh || pending ? "Review setup drafts" : 'Set up with Fe3dr · optional', () => a.setOpen(true))}
    {!a.open && (a.running || a.paused || a.review || a.delegated) && <Text accessibilityLiveRegion="polite">{a.status}</Text>}
    <Modal visible={a.open} animationType="slide" onRequestClose={() => a.setOpen(false)}>
      <SafeAreaView style={s.page}>
        <View style={s.header}>
          <View style={s.row}>
            <Text style={s.title}>Assisted setup</Text>
            <Pressable accessibilityRole="button" hitSlop={12} onPress={() => a.setOpen(false)}><Text style={s.label}>Close</Text></Pressable>
          </View>
          <View style={s.track} accessibilityRole="progressbar" accessibilityLabel={a.delegated ? "Menu submissions" : "Draft progress"} accessibilityValue={{ min: 0, max: 100, now: a.progress }}>
            <View style={[s.fill, { width: `${a.progress}%` }]} />
          </View>
          <Text accessibilityLiveRegion="polite">{a.status}</Text>
          {a.busy && <ActivityIndicator />}
          {!!a.error && <View accessibilityRole="alert"><Text>{a.error}</Text>{button('Reload', a.reload)}</View>}
        </View>
        <ScrollView key={a.running ? a.step : String(a.slot) + String(a.editing) + String(a.confirming)} contentContainerStyle={s.body} keyboardShouldPersistTaps="handled" automaticallyAdjustKeyboardInsets>
          {!!a.guidance && <Text>{a.guidance}</Text>}
          {(a.running || a.delegated) && button('Check status', a.reload)}
          {a.running && button('Pause and edit', () => a.action('pause'))}
          {a.delegated && <>
            <Text style={s.title}>Automatic submission is on</Text>
            <Text>{grantSummary(record)}</Text>
            <Text>Only verified kitchens can submit. Revoking stops future work and leaves sent dishes under review.</Text>
            {button('Revoke permission', a.revoke)}
          </>}
          {a.review && a.remaining.length > 0 && <>
            <Text style={s.title}>Let Fe3dr submit your menu?</Text>
            {a.confirming ? <>
              <Text>{delegationTerms}</Text>
              {a.remaining.map((dish, n) => <View key={n} style={s.receipt}>
                <Text style={s.label}>{dish.name} · {a.currency} {dish.price.toFixed(2)}</Text>
                <Text>{details(dish)}</Text><Text>{dish.description}</Text>
                <View style={s.row}>{dish.photos.map(id => <Photo key={id} id={id} />)}</View>
              </View>)}
              {button('Lock menu and authorise for 7 days', () => a.authorize(refresh || pending ? undefined : apply), true)}
              {button('Back', () => a.setConfirming(false))}
            </> : button('Review permissions', () => a.setConfirming(true))}
          </>}
          {!a.confirming && <>
          {!!record.plan.description && <Text style={s.story}>{record.plan.description}</Text>}
          {!a.running && <View style={s.row}>
            {a.items.map((dish, n) => <View key={n}>{button((dish.submitted ? '✓ ' : '') + dish.name, () => a.select(n), n === a.slot)}</View>)}
            {!locked && !a.editing && a.items.length < 12 && button('+ Add dish', () => a.select(a.items.length, true))}
          </View>}
          {a.editing ? <>
            {a.slot === 0 && <>
              <Text>Kitchen name and hours · optional</Text>
              <TextInput style={s.input} accessibilityLabel="Kitchen name" placeholder="Kitchen name" maxLength={80}
                value={a.profile.kitchen} onChangeText={kitchen => a.setProfile({ ...a.profile, kitchen })} />
              <View style={s.row}>{days.map((day, n) => <View key={day}>{button(day, () => a.toggleOpen(n), a.profile.weekdays.includes(n))}</View>)}</View>
              {(['open', 'close'] as const).map(key => <TextInput key={key} style={s.input} accessibilityLabel={key}
                placeholder={key === 'open' ? 'Open · 09:00' : 'Close · 18:00'} value={a.profile[key]}
                onChangeText={value => a.setProfile({ ...a.profile, [key]: value })} />)}
            </>}
            <Text style={s.title}>What will you serve?</Text>
            {(['name', 'price', 'size', 'serves'] as const).map((key, n) => {
              const label = ['Dish name', 'Price (' + a.currency + ')', 'Portion size', 'Serves'][n];
              return <View key={key}><Text>{label}</Text>
                <TextInput style={s.input} accessibilityLabel={label} value={fields[key]} maxLength={80}
                  placeholder={['Dal', '120', '300 ml', '1'][n]} keyboardType={key === 'price' ? 'decimal-pad' : key === 'serves' ? 'number-pad' : 'default'}
                  onChangeText={value => a.setFields({ ...fields, [key]: value })} /></View>;
            })}
            <Text>When is it available? Leave both blank for every day.</Text>
            <View style={s.row}>{days.map((day, n) => <View key={day}>{button(day, () => a.toggle(n), fields.days.includes(n))}</View>)}</View>
            <Text>Specific dates, separated by commas</Text>
            <TextInput accessibilityLabel="Dates" placeholder="YYYY-MM-DD" style={s.input} value={fields.dates} onChangeText={dates => a.setFields({ ...fields, dates })} />
            {button('Save dish and choose photos', a.save, true)}
          </> : <>
            {item && <>
              <Text style={s.title}>{item.name} · {a.currency} {item.price.toFixed(2)}</Text>
              <Text>{details(item)}</Text>
              {!!item.description && <Text>{item.description}</Text>}
              <View style={s.row}>{item.photos.map(id => <View key={id}><Photo id={id} />
                {!locked && button('Remove', () => a.photos(async () => [new FormData()], id))}</View>)}</View>
              {!locked && button('Edit dish', () => a.select(a.slot, true))}
              {!locked && item.photos.length < 5 && button('Add food photos · ' + item.photos.length + '/5', () => a.photos(() => pick(5 - item.photos.length)))}
            </>}
            {!locked && <>
              <Text>What should we highlight?</Text>
              <TextInput accessibilityLabel="Notes for Fe3dr" style={s.input} multiline maxLength={400} value={a.notes} onChangeText={a.setNotes} />
              <Text>{consent}</Text>
              {button(a.review ? "Rewrite drafts" : a.paused ? (a.notes === record.plan.notes ? "Authorise and resume" : "Authorise and restart") : "Authorise and start", () => a.action('run'), !a.review, !a.canRun)}
            </>}
            {a.review && !refresh && !pending && <>
              <Text>Fills blank kitchen details and applies any opening hours you entered. You can submit dishes yourself from Menu after approval. Finishing locks this draft.</Text>
              {button('Use drafts without delegation', () => finished ? apply(record.plan.description) : a.action('finish', apply), true)}
            </>}
            {refresh && !finished && a.review && button('Lock reviewed drafts', () => a.action('finish'), true)}
            {refresh && finished && item && !item.submitted && <>
              {a.premium && <TextInput style={s.input} accessibilityLabel="Reason for premium price" placeholder="Why this price?" value={a.reason} maxLength={400} onChangeText={a.setReason} />}
              <Text>Photos become public when submitted. Fe3dr reviews each dish.</Text>
              {button(a.premium ? 'Accept repeat-order risk and submit' : 'Submit this dish for approval', a.submit, true)}
            </>}
          </>}
          </>}
          <Text style={s.muted}>{retention}</Text>
          {!refresh && !pending && !locked && button("Open on another device", () => {
            void Share.share({ message: "Sign in with your vendor account to continue " + portal + "/onboarding?docket=1" });
          })}
        </ScrollView>
      </SafeAreaView>
    </Modal>
  </View>;
}

const { ink, herb, paper, mist } = theme.colors;
const s = StyleSheet.create({
  page: { flex: 1, backgroundColor: paper },
  wrap: { paddingHorizontal: 16, paddingVertical: 6 },
  header: { padding: 20, gap: 12 },
  body: { padding: 20, gap: 14 },
  row: { flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 },
  title: { color: ink.DEFAULT, fontSize: 21, fontWeight: '700' },
  label: { color: ink.DEFAULT, fontWeight: '600' },
  button: { minHeight: 44, borderWidth: 1, borderColor: mist.DEFAULT, padding: 12, borderRadius: 14, alignItems: 'center', justifyContent: 'center' },
  primary: { backgroundColor: herb.DEFAULT },
  inverse: { color: paper },
  dim: { opacity: 0.5 },
  input: { padding: 12, marginTop: 5, borderWidth: 1, borderRadius: 12, borderColor: mist.DEFAULT, color: ink.DEFAULT },
  receipt: { gap: 8, borderBottomWidth: 1, borderColor: mist.DEFAULT, paddingBottom: 12 },
  story: { backgroundColor: mist.DEFAULT, padding: 16, lineHeight: 22, borderRadius: 16 },
  photo: { height: 96, width: 96, borderRadius: 12 },
  muted: { color: ink.muted },
  track: { height: 6, borderRadius: 6, backgroundColor: mist.DEFAULT },
  fill: { height: 6, borderRadius: 6, backgroundColor: herb.DEFAULT },
});
