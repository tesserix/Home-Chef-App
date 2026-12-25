import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient } from '../services/api-client';
import {
  activeKitchen, activityPath, type Activity, chooseKitchen, currentKitchen, permissions, personActions,
  roleLabel, teamError, teamPath, type Kitchen, type Team, type TeamAction,
} from '../services/kitchen-scope';

const actionStyle = 'rounded-lg border px-3 py-2 text-sm font-medium hover:bg-secondary disabled:opacity-50';
const inputStyle = 'w-full rounded-lg border bg-background p-3 text-base';

export function KitchenTeam() {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');
  const [email, setEmail] = useState('');
  const [code, setCode] = useState('');
  const [role, setRole] = useState<Kitchen['role']>('chef');
  const selected = currentKitchen();
  const id = selected?.id ?? '';
  const activity = useQuery({
    queryKey: ['kitchen-activity', id],
    enabled: Boolean(selected?.verified),
    queryFn: () => apiClient.get<Activity>(activityPath),
    retry: false,
    refetchInterval: 20_000,
  });
  useEffect(() => {
    if (!selected) return;
    if ((activity.error as {httpStatus?:number} | null)?.httpStatus === 403) chooseKitchen();
    else if (activity.data && activity.data.role !== selected.role) chooseKitchen({...selected, role:activity.data.role});
  }, [activity.data, activity.error, selected]);
  const { data, isError, isFetching, refetch } = useQuery({
    queryKey: ['kitchen-team', id],
    enabled: open,
    staleTime: 0,
    queryFn: async () => {
      const team = await apiClient.get<Team>(teamPath, {teamId: id});
      const primary = activeKitchen(team.kitchens, id);
      if (!id && primary) return apiClient.get<Team>(teamPath, {teamId: primary.id});
      return team;
    },
  });
  const active = activeKitchen(data?.kitchens ?? [], id);

  async function change(command: TeamAction, confirmation?: string) {
    if (busy || (confirmation && !window.confirm(confirmation))) return;
    setBusy(true);
    setNotice('');
    try {
      const result = await apiClient.post<{kitchenId:string}>(teamPath, { ...command, kitchenId: active?.id });
      if (command.action === 'leave') return chooseKitchen();
      setEmail('');
      setCode('');
      setRole('chef');
      const fresh = await refetch();
      if (command.action === 'accept') {
        const joined = fresh.data?.kitchens.find(k => k.id === result.kitchenId);
        if (joined) return chooseKitchen(joined);
      }
      setNotice(['invite','resend'].includes(command.action) ? 'Invitation sent. The code expires in 48 hours.' : 'Team updated.');
    } catch (error) {
      setNotice(teamError(error));
      await refetch();
    } finally {
      setBusy(false);
    }
  }

  return <>
    <button type="button" className="max-w-[48vw] truncate rounded-lg px-3 py-2 text-sm font-medium text-primary hover:bg-secondary"
      onClick={() => { setOpen(true); dialog.current?.showModal(); }}>
      Team &amp; Access{selected && ' · ' + selected.name + ' · ' + roleLabel(selected)}
      {activity.data?.pending ? ' · '+activity.data.pending+' pending' : ''}
    </button>
    <dialog ref={dialog} aria-label="Team and access" onClose={() => { setOpen(false); setCode(''); setNotice(''); }}
      className="m-auto max-h-[88vh] w-[min(94vw,34rem)] overflow-y-auto rounded-2xl bg-card p-6 text-foreground shadow-xl backdrop:bg-black/40">
      <header className="flex items-center justify-between">
        <h2 className="text-xl font-semibold">Team &amp; Access</h2>
        <button type="button" className={actionStyle} onClick={() => dialog.current?.close()}>Close</button>
      </header>
      <p role="status" className="my-3 text-sm">{isFetching ? 'Checking access…' : notice}</p>
      {isError ? <button type="button" className={actionStyle} onClick={() => void refetch()}>Could not load kitchens. Retry</button> :
      data && <fieldset disabled={busy || isFetching} className="space-y-5">
        <section className="space-y-2">
          <h3 className="font-semibold">My kitchens</h3>
          {data.kitchens.map(k => <button key={k.id} type="button" className={actionStyle + ' block w-full text-left'}
            aria-pressed={k.id === active?.id} onClick={() => chooseKitchen(k)}>
            {k.name} · {roleLabel(k)}{k.id === active?.id ? ' · Current' : ''}{!k.verified && ' · Not verified'}
          </button>)}
          {!data.kitchens.some(k => k.primary) && <button type="button" className={actionStyle}
            onClick={() => id ? chooseKitchen() : void change({action:'start'})}>
            {id ? 'Create my own kitchen' : 'Start a kitchen to invite your team'}
          </button>}
          {id && !active && <button type="button" onClick={() => chooseKitchen()}>Access ended. Return to my account</button>}
        </section>
        <form className="space-y-2 border-t pt-4" onSubmit={e => { e.preventDefault(); void change({action:'accept',code}); }}>
          <label className="font-semibold">Join with an email invitation
            <input className={inputStyle} required autoComplete="off" value={code} onChange={e => setCode(e.target.value.trim())} placeholder="Paste invitation code" />
          </label>
          <button className={actionStyle}>Join kitchen</button>
        </form>
        {active?.role === 'owner' && <>
          <form className="space-y-3 border-t pt-4" onSubmit={e => {
            e.preventDefault();
            void change({action:'invite',email,role},role==='owner' ? 'Grant full kitchen and payout access to '+email+'?' : undefined);
          }}>
            <h3 className="font-semibold">Invite to {active.name}</h3>
            <p className="text-sm text-muted-foreground">{permissions}</p>
            <label className="block text-sm">Email<input className={inputStyle} type="email" required value={email} onChange={e => setEmail(e.target.value)} /></label>
            <label className="block text-sm">Role<select className={inputStyle} value={role} onChange={e => setRole(e.target.value as Kitchen['role'])}>
              <option value="chef">Chef</option><option value="owner">Co-owner</option>
            </select></label>
            <button className="rounded-lg bg-primary px-4 py-3 font-medium text-primary-foreground">Send invitation</button>
          </form>
          {[...data.members,...data.invites].map(person => <div key={person.id} className="space-y-2 border-t pt-3">
            <p className="break-all text-sm">{person.email}{person.self && ' (you)'} · {roleLabel(person)}
              {person.expiresAt && (Date.parse(person.expiresAt) < Date.now() ? ' · Expired' : ' · Invited')}
            </p>
            <div className="flex gap-2">{personActions(person).map(([label, command]) =>
              <button type="button" className={actionStyle} key={label} onClick={() => void change(command, label+' — '+person.email+'?')}>{label}</button>)}</div>
          </div>)}
        </>}
        {active && <button type="button" className={actionStyle + ' text-destructive'} onClick={() => void change({action:'leave'},'Leave '+active.name+' and lose access?')}>Leave kitchen</button>}
      </fieldset>}
    </dialog>
  </>;
}
