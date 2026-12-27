import { useEffect, useState } from 'react';
import { Alert, Modal, Pressable, StyleSheet, Text, TextInput, View } from 'react-native';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { router } from 'expo-router';
import { theme } from '@homechef/mobile-shared/theme';
import { api } from '../lib/api';
import { useKitchen } from '../store/kitchen';
import { useAuthStore } from '../store/auth-store';
import {
  activeKitchen, activityPath, type Activity, permissions, personActions, roleLabel, teamError, teamPath,
  type Kitchen, type Team, type TeamAction,
} from '../lib/kitchen-scope';

export function KitchenTeam() {
  const selected = useKitchen(s => s.selected);
  const id = selected?.id ?? '';
  const client = useQueryClient();
  const [joining, setJoining] = useState(false);
  const [open,setOpen] = useState(false);
  const [busy,setBusy] = useState(false);
  const [email,setEmail] = useState('');
  const [code,setCode] = useState('');
  const [role,setRole] = useState<Kitchen['role']>('chef');
  const [notice,setNotice] = useState('');
  const activity = useQuery({
    queryKey: ['kitchen-activity', id],
    enabled: Boolean(selected?.verified),
    queryFn: async () => (await api.get<Activity>(activityPath)).data,
    retry: false,
    refetchInterval: 20_000,
  });
  useEffect(() => {
    if (!selected) return;
    const status = (activity.error as {response?:{status:number}} | null)?.response?.status;
    if (status === 403) {
      client.clear();
      useKitchen.setState({selected:undefined});
      router.replace('/(tabs)');
    } else if (activity.data && selected.role !== activity.data.role) {
      useKitchen.setState({selected:{...selected, role:activity.data.role}});
      void client.resetQueries();
    }
  }, [activity.data, activity.error, selected, client]);
  const {data,isFetching,isError,refetch} = useQuery({
    queryKey: ['kitchen-team',id],
    enabled: open,
    staleTime: 0,
    queryFn: async () => {
      const {data: team} = await api.get<Team>(teamPath,{params:{teamId:id}});
      const primary = activeKitchen(team.kitchens,id);
      if (!id && primary) return (await api.get<Team>(teamPath,{params:{teamId:primary.id}})).data;
      return team;
    },
  });
  const active = activeKitchen(data?.kitchens ?? [],id);
  function close() {
    setJoining(false);
    setEmail('');
    setRole('chef');
    setCode('');
    setNotice('');
    setOpen(false);
  }
  function choose(kitchen?: Kitchen) {
    close();
    client.clear();
    useKitchen.setState({selected:kitchen});
    router.replace(kitchen?.verified && kitchen.role === 'chef' ? '/(tabs)/orders' : '/(tabs)');
    void client.invalidateQueries();
  }
  async function change(command: TeamAction) {
    if (busy) return;
    setBusy(true);
    setNotice('');
    try {
      const {data: result} = await api.post<{kitchenId:string}>(teamPath,{...command,kitchenId:active?.id});
      if (command.action === 'leave') return choose();
      setEmail('');
      setCode('');
      setRole('chef');
      const fresh = await refetch();
      if (command.action === 'accept') {
        const joined = fresh.data?.kitchens.find(k => k.id === result.kitchenId);
        if (joined) return choose(joined);
      }
      setNotice(['invite','resend'].includes(command.action) ? 'Invitation sent. The code expires in 48 hours.' : 'Team updated.');
    } catch (error) {
      setNotice(teamError(error));
      await refetch();
    } finally {
      setBusy(false);
    }
  }
  function confirm(label:string, command:TeamAction) {
    Alert.alert(label,command.role === 'owner' ? permissions : 'This will change access to '+active?.name+'.',[
      {text:'Cancel',style:'cancel'}, {text:'Confirm',onPress:() => void change(command)},
    ]);
  }
  const locked = busy || isFetching;
  function button(label: string, press: () => void, kind: 'primary' | 'secondary' | 'danger' = 'secondary', invalid = false) {
    const disabled = locked || invalid;
    return (
      <Pressable key={label} accessibilityLabel={label} accessibilityRole="button"
        accessibilityState={{ disabled }} disabled={disabled} onPress={press}
        style={[styles.button, kind === 'primary' && styles.primary,
          disabled && styles.dim]}>
        <Text style={[styles.label, kind === 'primary' && styles.inverse, kind === 'danger' && styles.danger]}>{label}</Text>
      </Pressable>
    );
  }

  function invite() {
    const command: TeamAction = { action: 'invite', email: email.trim(), role };
    if (role === 'owner') confirm('Invite ' + command.email + ' as co-owner?', command);
    else void change(command);
  }

  return <>
    <SafeAreaView edges={['top']} style={styles.bar}>
      <Pressable accessibilityRole="button" style={styles.row} onPress={() => setOpen(true)}>
        <Text numberOfLines={1} style={[styles.label, styles.flex]}>
          Team &amp; Access{selected ? ' · ' + selected.name + ' · ' + roleLabel(selected) : ''}
        </Text>
        {activity.data?.pending ? <Text style={styles.badge}>{activity.data.pending} pending</Text> : null}
        <Text style={styles.title}>›</Text>
      </Pressable>
    </SafeAreaView>
    <Modal animationType="slide" visible={open} onRequestClose={close} presentationStyle="pageSheet">
      <SafeAreaView style={styles.sheet}>
        <View style={styles.header}>
          <Text accessibilityRole="header" style={[styles.title, styles.flex]}>Team &amp; Access</Text>
          <Pressable accessibilityRole="button" hitSlop={8} onPress={close} style={styles.done}>
            <Text style={styles.label}>Done</Text>
          </Pressable>
        </View>
        <KeyboardAwareScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
          {isFetching || notice ? <Text accessibilityLiveRegion="polite" style={styles.note}>
            {isFetching ? 'Checking access…' : notice}
          </Text> : null}
          {isError ? button('Could not load kitchens. Retry', () => void refetch()) : data && <>
            <View style={styles.section}>
              <Text style={styles.heading}>My kitchens</Text>
              <View style={styles.card}>
                {data.kitchens.map(k => {
                  const current = k.id === active?.id;
                  return <Pressable key={k.id} accessibilityRole="button" accessibilityState={{ selected: current }}
                    disabled={locked || current} onPress={() => choose(k)} style={styles.row}>
                    <View style={styles.flex}>
                      <Text style={styles.name}>{k.name}</Text>
                      <Text style={styles.note}>{roleLabel(k)}{!k.verified && ' · Not verified'}</Text>
                    </View>
                    {current ? <Text style={styles.badge}>Current</Text> : <Text style={styles.label}>Switch</Text>}
                  </Pressable>;
                })}
                {!data.kitchens.some(k => k.primary) && button(id ? 'Create my own kitchen' : 'Start a kitchen to invite your team',
                  () => id ? choose() : void change({ action: 'start' }))}
                {id && !active ? button('Access ended. Return to my account', () => choose()) : null}
                <Pressable accessibilityRole="button" accessibilityState={{ expanded: joining }} disabled={locked}
                  onPress={() => setJoining(!joining)} style={[styles.row, styles.divider]}>
                  <Text style={[styles.label, styles.flex]}>Join a kitchen</Text>
                  <Text style={styles.title}>{joining ? '−' : '+'}</Text>
                </Pressable>
                {joining && <>
                  <TextInput accessibilityLabel="Invitation code" style={styles.input} value={code}
                    placeholder="Paste invitation code" placeholderTextColor={c.ink.muted}
                    autoCapitalize="none" autoCorrect={false} onChangeText={setCode} editable={!busy} />
                  {button('Join kitchen', () => void change({ action: 'accept', code: code.trim() }), 'primary', !code.trim())}
                </>}
              </View>
            </View>
            {active?.role === 'owner' && <>
              <View style={styles.section}>
                <Text style={styles.heading}>Team at {active.name}</Text>
                <View style={styles.card}>
                  {[...data.members, ...data.invites].map((person, index) => {
                    const label = roleLabel(person.self ? active : person);
                    const actions = personActions(person);
                    const status = person.expiresAt
                      ? Date.parse(person.expiresAt) < Date.now() ? 'Expired' : 'Invited'
                      : '';
                    return <View key={person.id} style={[styles.section, index > 0 && styles.divider]}>
                      <View accessible accessibilityLabel={person.email + (person.self ? ', you' : '') + ', ' + label +
                        (status ? ', ' + status : '')}>
                        <Text style={styles.label}>{person.email}</Text>
                        <Text style={styles.note}>{person.self && 'You · '}{label}
                          {status ? ' · ' + status : ''}
                        </Text>
                      </View>
                      {!!actions.length && <View style={styles.actions}>
                        {actions.map(([name, command]) => button(name, () => confirm(name + ' — ' + person.email + '?', command),
                          ['remove', 'revoke'].includes(command.action) ? 'danger' : 'secondary'))}
                      </View>}
                    </View>;
                  })}
                </View>
              </View>
              <View style={styles.section}>
                <Text style={styles.heading}>Invite a teammate</Text>
                <View style={styles.card}>
                  <TextInput style={styles.input} value={email} accessibilityLabel="Email address" placeholder="Email address"
                    placeholderTextColor={c.ink.muted} keyboardType="email-address" autoCapitalize="none"
                    autoCorrect={false} onChangeText={setEmail} editable={!busy} />
                  <View style={styles.segment}>
                    {(['chef', 'owner'] as const).map(value => (
                      <Pressable key={value} accessibilityRole="radio" accessibilityState={{ checked: role === value }}
                        disabled={locked} style={[styles.option, role === value && styles.chosen]} onPress={() => setRole(value)}>
                        <Text style={styles.label}>{roleLabel({ role: value })}</Text>
                      </Pressable>
                    ))}
                  </View>
                  <Text style={styles.note}>{role === 'chef' ? 'Chefs manage orders, menus and stock.'
                    : 'Co-owners have full access, including payouts and team changes.'}</Text>
                  {button('Send invitation', invite, 'primary', !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim()))}
                </View>
              </View>
            </>}
            {active && (active.primary && !data.members.some(m => !m.self && m.role === 'owner')
              ? <Text style={styles.note}>Add a co-owner before leaving this kitchen.</Text>
              : button('Leave kitchen', () => confirm('Leave ' + active.name + '?', { action: 'leave' }), 'danger'))}
          </>}
          {button('Sign out', () => { close(); void useAuthStore.getState().logout(); })}
        </KeyboardAwareScrollView>
      </SafeAreaView>
    </Modal>
  </>;
}

const c = theme.colors;
const styles = StyleSheet.create({
  flex: { flex: 1 },
  bar: { backgroundColor: c.paper, paddingHorizontal: 18 },
  sheet: { flex: 1, backgroundColor: c.bone },
  header: { flexDirection: 'row', alignItems: 'center', paddingHorizontal: 20, minHeight: 60,
    borderBottomWidth: 1, borderColor: c.mist.DEFAULT, backgroundColor: c.paper },
  done: { minHeight: 44, justifyContent: 'center', paddingLeft: 12 },
  body: { padding: 16, gap: 20, paddingBottom: 40 },
  section: { gap: 8 },
  card: { backgroundColor: c.paper, padding: 16, borderRadius: theme.radius.lg, gap: 12, ...theme.shadow[1] },
  row: { flexDirection: 'row', alignItems: 'center', gap: 10, minHeight: 44 },
  actions: { flexDirection: 'row', gap: 8, flexWrap: 'wrap' },
  divider: { borderTopWidth: 1, borderColor: c.mist.DEFAULT, paddingTop: 10 },
  title: { fontFamily: 'Geist', fontSize: 21, color: c.ink.DEFAULT },
  heading: { fontFamily: 'Geist', fontSize: 17, paddingHorizontal: 4, color: c.ink.DEFAULT },
  name: { fontFamily: 'Geist', fontSize: 18, color: c.ink.DEFAULT },
  note: { fontFamily: 'Inter', fontSize: 14, lineHeight: 20, color: c.ink.soft },
  badge: { fontFamily: 'Inter-Medium', fontSize: 13, color: c.success.soft, backgroundColor: c.success.tint,
    paddingHorizontal: 10, paddingVertical: 5, borderRadius: theme.radius.full },
  segment: { flexDirection: 'row', padding: 4, backgroundColor: c.bone, borderRadius: theme.radius.md },
  option: { flex: 1, minHeight: 44, justifyContent: 'center', alignItems: 'center', borderRadius: theme.radius.DEFAULT },
  chosen: { backgroundColor: c.paper, ...theme.shadow[1] },
  button: { paddingHorizontal: 14, minHeight: 48, justifyContent: 'center', alignItems: 'center',
    borderRadius: theme.radius.md, backgroundColor: c.paper, borderWidth: 1, borderColor: c.mist.DEFAULT },
  label: { fontFamily: 'Inter-Medium', fontSize: 15, color: c.ink.DEFAULT },
  input: { borderWidth: 1, borderColor: c.mist.strong, borderRadius: theme.radius.md, padding: 14,
    fontFamily: 'Inter', fontSize: 16, color: c.ink.DEFAULT },
  primary: { backgroundColor: c.ink.DEFAULT, borderColor: c.ink.DEFAULT },
  inverse: { color: c.paper },
  danger: { color: c.destructive.DEFAULT },
  dim: { opacity: 0.5 },
});
