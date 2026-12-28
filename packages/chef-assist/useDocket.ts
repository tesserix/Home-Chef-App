import { useEffect, useRef, useState } from 'react';
import { currentTask, emptyDish, endpoint, hoursFor, parseDish, type Docket } from './docket';

export type Transport = {
  read(): Promise<Docket>;
  post(path: string, data: unknown): Promise<Docket>;
  upload(path: string, file: FormData): Promise<Docket>;
};

export function useDocket(client: Transport, refresh: (() => void) | undefined, currency: string) {
  const menu = !!refresh;
  const previousSent = useRef<number | undefined>(undefined);
  const [record, setRecord] = useState<Docket>();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [slot, setSlot] = useState(0);
  const [fields, setFields] = useState(emptyDish());
  const [profile, setProfile] = useState({ kitchen: "", open: "", close: "", weekdays: [] as number[] });
  const [notes, setNotes] = useState('');
  const [reason, setReason] = useState('');
  const [premium, setPremium] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [editing, setEditing] = useState(false);
  const lock = useRef(false);
  const revision = useRef(-1);

  function receive(next: Docket) {
    if (next.revision < revision.current) return;
    if (next.revision !== revision.current) setConfirming(false);
    revision.current = next.revision;
    setRecord(next);
    setNotes(next.plan.notes);
    const { kitchen, open, close, weekdays } = next.plan;
    setProfile({ kitchen, open, close, weekdays: weekdays ?? [] });
  }
  useEffect(() => {
    let active = true;
    client.read().then(d => {
      if (!active) return;
      receive(d);
      setEditing(!d.plan.items.length);
      if (d.state === 'running') setOpen(true);
    }).catch(() => { /* Optional feature may be disabled or unavailable. */ });
    return () => { active = false; };
  }, [client]);

  const running = record?.state === 'running';
  const delegated = record?.state === "delegated";
  useEffect(() => {
    if (!running && !delegated) return;
    let active = true;
    let checking = false;
    const timer = setInterval(() => {
      if (lock.current || checking) return;
      checking = true;
      client.read().then(d => {
        if (active && !lock.current) { receive(d); setError(''); }
      }).catch(() => { if (active && !lock.current) setError('Connection interrupted. Reconnecting…'); })
        .finally(() => { checking = false; });
    }, delegated ? 10000 : 3000);
    return () => { active = false; clearInterval(timer); };
  }, [running, delegated, client]);

  async function perform(task: () => Promise<void>) {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError('');
    try { await task(); }
    catch (e) {
      const err = e as { httpStatus?: number; response?: { status?: number } };
      const status = err.httpStatus ?? err.response?.status;
      if (menu && status === 422) setPremium(true);
      setError(status === 409 ? 'This draft changed. Reload before continuing.'
        : status === 412 ? "Draft currency differs from your verified market. Enter the dish in Menu with the correct price." : status === 429 ? 'Request limit reached. Please try later.'
        : menu && status === 422 ? 'Explain the premium price in 15–400 characters and acknowledge the risk.'
        : status === 422 ? 'Check the fields and choose smaller food photos.'
        : !status && e instanceof Error && e.name === 'Error' ? e.message
        : 'Could not save. Check your connection and retry.');
    } finally { lock.current = false; setBusy(false); }
  }
  const items = record?.plan.items ?? [];
  const sent = items.filter(item => item.submitted).length;
  useEffect(() => {
    if (!record) return;
    if (previousSent.current !== undefined && sent > previousSent.current) refresh?.();
    previousSent.current = sent;
  }, [sent, record, refresh]);
  const step = record?.plan.step ?? 0;
  const visible = record && record.state !== 'expired' &&
    (!menu || items.some(i => !i.submitted));
  const review = record?.state === 'ready' || record?.state === 'finished';
  const active = running ? step - 1 : slot;
  const item = items[active];
  const names = items.map(i => i.name);
  const paused = record?.state === 'paused';
  const task = currentTask(names, step);
  const total = items.length + 1;
  const progress = delegated ? Math.round(100 * sent / Math.max(items.length, 1))
    : review ? 100 : running || paused ? Math.round(100 * step / total) : 0;
  const status = delegated ? `Menu submissions · ${sent} of ${items.length}`
    : running || paused ? `${paused ? 'Paused' : 'Writing'} · ${task} · ${step} of ${total} saved (${progress}%)`
    : review ? 'Review your drafts' : 'Build your menu';
  const guidance = running ? 'You can close setup. Work continues in the background.'
    : paused && notes !== record.plan.notes ? 'Your notes changed. Start again from the kitchen story?'
    : paused ? `Continue with ${task}? Saved steps will be kept. Editing a dish, notes or photos restarts drafting.`
    : '';
  const change = (action: string, next: unknown[] = items) => client.post(endpoint, {
    action, id: record?.id, grantId: record?.grantId, revision: record?.revision,
    plan: action === "save" || action === "run"
      ? { ...profile, currency: record?.plan.currency || currency, items: next, notes }
      : undefined,
  });
  function select(index: number, edit = false) {
    setSlot(index);
    setEditing(edit);
    setFields(emptyDish(items[index]));
    setReason('');
    setPremium(false);
    setError('');
  }
  return {
    delegated, confirming, setConfirming,
    remaining: items.filter(i => !i.submitted),
    authorize: (apply?: (text: string) => void) => perform(async () => {
      const next = await change(record?.state === "ready" ? "finishAndDelegate" : "delegate");
      receive(next);
      setConfirming(false);
      apply?.(next.plan.description);
    }),
    revoke: () => perform(async () => { receive(await change("revoke")); }),
    profile, setProfile, currency: record?.plan.currency || currency,
    toggleOpen: (day: number) => setProfile({ ...profile, weekdays: profile.weekdays.includes(day)
      ? profile.weekdays.filter(n => n !== day) : [...profile.weekdays, day] }),
    record, open, setOpen, busy, error, visible, running, editing, fields, setFields, slot,
    item, items, notes, setNotes, reason, setReason, premium, review, select,
    status, guidance, paused, progress, steps: ['Kitchen story', ...names, 'Review'], step,
    canRun: items.length > 0 && items.every(i => i.photos.length > 0),
    reload: () => perform(async () => { const next = await client.read(); receive(next); select(0, !next.plan.items.length); }),
    save: () => perform(async () => {
      hoursFor(profile);
      const next: unknown[] = [...items];
      next[slot] = parseDish(fields);
      receive(await change('save', next));
      setEditing(false);
    }),
    toggle: (n: number) => setFields({ ...fields, days: fields.days.includes(n)
      ? fields.days.filter(day => day !== n) : [...fields.days, n] }),
    photos: (pick: () => Promise<FormData[]>, remove?: string) => perform(async () => {
      const files = await pick();
      if (!remove && files.length + (item?.photos.length ?? 0) > 5) throw Error('Choose up to five photos per dish.');
      let version = record!.revision;
      for (const file of files) {
        const path = endpoint + "/photos?docket=" + record!.id + "&slot=" + slot + '&revision=' + version;
        const result = remove ? await client.post(path + '&remove=' + remove, {}) : await client.upload(path, file);
        version = result.revision;
        setRecord(result);
        revision.current = version;
      }
    }),
    action: (action: 'run' | 'pause' | 'finish', apply?: (text: string) => void) => perform(async () => {
      const next = await change(action);
      receive(next);
      if (action === 'finish') apply?.(next.plan.description);
    }),
    submit: () => perform(async () => {
      const result = await client.post('/chef/menu/docket', {
        id: record?.id, revision: record?.revision, slot, review: premium ? { reason, acknowledged: true } : undefined,
      });
      receive(result);
      select(Math.max(0, result.plan.items.findIndex(i => !i.submitted)));
    }),
  };
}
