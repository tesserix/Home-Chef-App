import { theme } from '@homechef/mobile-shared/theme';
import { useEffect, useState } from 'react';
import { Alert, Modal, Pressable, StyleSheet, Text, TextInput, View } from 'react-native';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { router } from 'expo-router';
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
  const places = [...(data?.members ?? []), ...(data?.invites ?? [])].filter(
    person => person.role === 'owner' && !person.primary && (!person.expiresAt || Date.parse(person.expiresAt) > Date.now())
  ).length;
  const full = places >= 5;
  function close() {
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
  function button(label:string, press:()=>void, primary=false, blocked=false) {
    const disabled = Boolean(busy || isFetching || blocked);
    const destructive = ['Remove','Revoke','Leave kitchen','Sign out'].includes(label);
    const option = label === 'Chef' || label === 'Co-owner';
    return <Pressable key={label} accessibilityRole="button" accessibilityLabel={label}
      accessibilityState={{disabled, selected:option ? primary : undefined}}
      disabled={disabled} onPress={press}
      style={[styles.button, option && styles.option, primary && styles.primary, disabled && styles.disabled]}>
      <Text style={[styles.label,primary && styles.inverse,destructive && styles.danger]}>{label}</Text>
    </Pressable>;
  }
  return <>
    <SafeAreaView edges={['top']} style={styles.bar}>
      <Pressable accessibilityRole="button" style={styles.button} onPress={() => setOpen(true)}>
        <Text numberOfLines={1} style={styles.label}>Team &amp; Access{selected ? ' · '+selected.name+' · '+roleLabel(selected) : '  ›'}{activity.data?.pending ? ' · '+activity.data.pending+' pending' : ''}</Text>
      </Pressable>
    </SafeAreaView>
    <Modal animationType="slide" visible={open} onRequestClose={close} presentationStyle="pageSheet">
      <SafeAreaView edges={['bottom']} style={styles.sheet}>
        <View style={styles.header}><Text style={styles.title}>Team &amp; Access</Text>
          <Pressable accessibilityRole="button" style={styles.button} onPress={close}><Text style={styles.label}>Done</Text></Pressable>
        </View>
        {isFetching || notice || busy ? <Text accessibilityLiveRegion="polite" style={styles.notice}>{busy ? 'Saving…' : isFetching ? 'Checking access…' : notice}</Text> : null}
        <KeyboardAwareScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
          {isError ? button('Could not load kitchens. Retry',()=>void refetch()) : data && <>
            <Text style={styles.title}>My kitchens</Text>
            {data.kitchens.map(k => <View key={k.id}>{button(k.name+' · '+roleLabel(k)+(k.id===active?.id?' · Current':'')+(k.verified?'':' · Not verified'),()=>choose(k),k.id===active?.id)}</View>)}
            {!data.kitchens.some(k => k.primary) && button(id ? 'Create my own kitchen' : 'Start a kitchen to invite your team',()=>id ? choose() : void change({action:'start'}))}
            {id && !active ? button('Access ended. Return to my account',()=>choose()) : null}
            {active?.role === 'owner' && <>
              <View style={styles.card}>
                <Text style={styles.title}>Invite to {active.name}</Text>
                <Text style={styles.copy}>{permissions}</Text>
                <Text style={styles.label}>{String(places) + ' of 5 co-owner places used'}</Text>
                <Text style={styles.copy}>Pending invitations reserve a place for 48 hours.</Text>
                <View style={styles.row}>
                  {button('Chef',()=>setRole('chef'),role==='chef')}
                  {button('Co-owner',()=>setRole('owner'),role==='owner',full)}
                </View>
                <TextInput style={styles.input} value={email} accessibilityLabel="Email address" placeholder="Email address" keyboardType="email-address" autoCapitalize="none" autoCorrect={false} onChangeText={setEmail} />
                {button('Send invitation',()=>{
                  const invite = {action:'invite' as const, email:email.trim(), role};
                  if (role==='owner') confirm('Invite '+invite.email+' as co-owner?',invite);
                  else void change(invite);
                },true,!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim()) || (role==='owner' && full))}
              </View>
              {[data.members,data.invites].map((people,index)=>people.length ? <View key={index} style={styles.card}>
                <Text style={styles.title}>{index ? 'Invitations' : 'Team members'} · {people.length}</Text>
                {people.map(person=>{
                  const expired = Boolean(person.expiresAt && Date.parse(person.expiresAt)<=Date.now());
                  return <View key={person.id} style={styles.person}>
                    <Text style={styles.label}>{person.email}{person.self?' (you)':''}</Text>
                    <Text style={styles.copy}>{roleLabel(person)}{person.expiresAt ? expired ? ' · Expired':' · Pending':''}</Text>
                    {!person.self && <View style={styles.row}>{personActions(person).map(([label,command])=>
                      button(label,()=>confirm(label+' — '+person.email+'?',command),false,
                        full && (command.role==='owner' || (command.action==='resend' && expired && person.role==='owner')))
                    )}</View>}
                  </View>;
                })}
              </View> : null)}
            </>}
            <View style={styles.card}>
              <Text style={styles.title}>Join a kitchen</Text>
              <TextInput accessibilityLabel="Invitation code" style={styles.input} value={code} placeholder="Paste invitation code" autoCapitalize="none" autoCorrect={false} onChangeText={setCode} />
              {button('Join kitchen',()=>void change({action:'accept',code:code.trim()}),true,!code.trim())}
            </View>
            {active && button('Leave kitchen',()=>confirm('Leave '+active.name+'?',{action:'leave'}))}
          </>}
          {button('Sign out',()=>{close(); void useAuthStore.getState().logout();})}
        </KeyboardAwareScrollView>
      </SafeAreaView>
    </Modal>
  </>;
}

const {ink, paper, bone, mist, destructive} = theme.colors;
const styles=StyleSheet.create({
  bar:{backgroundColor:bone},
  sheet:{flex:1,backgroundColor:bone},
  header:{flexDirection:'row',alignItems:'center',justifyContent:'space-between',paddingHorizontal:18,paddingVertical:8,backgroundColor:paper},
  row:{flexDirection:'row',alignItems:'center',gap:8,flexWrap:'wrap'},
  body:{padding:16,gap:12,paddingBottom:48},
  card:{padding:16,gap:12,backgroundColor:paper,borderRadius:18},
  person:{paddingTop:12,borderTopWidth:1,borderColor:mist.DEFAULT,gap:6},
  title:{fontSize:19,fontWeight:'600',color:ink.DEFAULT},
  copy:{fontSize:14,lineHeight:20,color:ink.soft},
  notice:{paddingHorizontal:18,paddingVertical:12,color:ink.DEFAULT},
  button:{paddingHorizontal:14,minHeight:44,justifyContent:'center',alignItems:'center',borderRadius:12,backgroundColor:bone},
  option:{flexGrow:1,flexBasis:100},
  label:{fontSize:15,fontWeight:'600',color:ink.DEFAULT},
  input:{borderWidth:1,borderColor:mist.DEFAULT,borderRadius:12,padding:14,fontSize:16,color:ink.DEFAULT},
  primary:{backgroundColor:ink.DEFAULT},
  disabled:{opacity:0.5},
  inverse:{color:paper},
  danger:{color:destructive.DEFAULT},
});
