import { useKitchenCurrency } from '@/shared/hooks/useKitchenMoney';
import { useOnboardingCurrency } from '../currency';
import { useEffect, useRef, useState } from 'react';
import { ChefHat, X } from 'lucide-react';
import { apiClient } from '@/shared/services/api-client';
import { useOnboardingStore } from '@/app/store/onboarding-store';
import { consent, days, delegationTerms, details, endpoint, grantSummary, hoursFor, retention, type Docket } from '../../../../../../packages/chef-assist/docket';
import { useDocket, type Transport } from '../../../../../../packages/chef-assist/useDocket';

const client: Transport = {
  read: () => apiClient.get<Docket>(endpoint),
  post: (path, data) => apiClient.post<Docket>(path, data),
  upload: (path, data) => apiClient.postForm<Docket>(path, data),
};
const primary = 'rounded-xl bg-primary px-5 py-3 font-semibold text-primary-foreground disabled:opacity-50';
const secondary = 'rounded-xl border px-4 py-2 font-medium hover:bg-secondary disabled:opacity-50';
const input = 'mt-1 block w-full rounded-lg border bg-background px-3 py-2';

async function prepare(files: File[], remaining: number) {
  if (files.length > remaining) throw Error('Choose up to five photos per dish.');
  const forms: FormData[] = [];
  for (const file of files) {
    if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type) || file.size > 5 * 1024 * 1024)
      throw Error('Choose JPEG, PNG or WebP files up to 5 MB each.');
    const bitmap = await createImageBitmap(file);
    const scale = Math.min(1, 1200 / Math.max(bitmap.width, bitmap.height));
    const canvas = document.createElement('canvas');
    canvas.width = Math.round(bitmap.width * scale);
    canvas.height = Math.round(bitmap.height * scale);
    canvas.getContext('2d')!.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    bitmap.close();
    const blob = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, 'image/jpeg', 0.82));
    if (!blob) throw Error('Could not read this photo.');
    const data = new FormData();
    data.append('file', blob, 'dish.jpg');
    forms.push(data);
  }
  return forms;
}

function Photo({ id }: { id: string }) {
  const [src, setSrc] = useState('');
  useEffect(() => {
    let current = true;
    let url = '';
    apiClient.getBlob(endpoint + '/photos/' + id).then(blob => {
      if (current) { url = URL.createObjectURL(blob); setSrc(url); }
    }).catch(() => setSrc(''));
    return () => { current = false; if (url) URL.revokeObjectURL(url); };
  }, [id]);
  return <img className="size-20 rounded-lg object-cover" src={src || undefined} alt="Dish preview" />;
}

export function AssistedSetup({ refresh, pending = false }: { pending?: boolean; refresh?: () => void }) {
  const country = useOnboardingStore(s => s.data.kitchenAddress.country);
  const draftCurrency = useOnboardingCurrency(country);
  const kitchenCurrency = useKitchenCurrency();
  const currency = refresh ? kitchenCurrency : draftCurrency;
  if (!currency) return null;
  return <KitchenDocket refresh={refresh} pending={pending} currency={currency} />;
}

function KitchenDocket({ refresh, pending, currency }: { refresh?: () => void; pending: boolean; currency: string }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const a = useDocket(client, refresh, currency);
  const { record, item, fields, setOpen } = a;
  useEffect(() => {
    if (new URLSearchParams(location.search).get('docket') === '1') setOpen(true);
  }, [setOpen]);
  useEffect(() => {
    if (a.open && a.visible) dialog.current?.showModal?.();
    else dialog.current?.close?.();
  }, [a.open, a.visible]);
  useEffect(() => {
    if (a.open) dialog.current?.scrollTo?.({ top: 0 });
  }, [a.open, a.step, a.slot, a.editing, a.confirming]);
  if (!a.visible || !record) return null;
  const finished = record.state === 'finished';
  const locked = a.running || finished || a.delegated;
  function apply(text: string) {
    const store = useOnboardingStore.getState();
    const plan = a.record!.plan;
    const operatingHours = hoursFor(plan);
    store.updateData({
      description: store.data.description.trim() ? store.data.description : text,
      businessName: store.data.businessName.trim() ? store.data.businessName : plan.kitchen,
      ...(operatingHours ? { operatingHours } : {}),
    });
    a.setOpen(false);
  }
  return <>
    <button type="button" className="mb-4 flex w-full items-center gap-3 rounded-2xl border bg-secondary p-4 text-left"
      onClick={() => a.setOpen(true)}>
      <ChefHat aria-hidden className="text-primary" />
      <span><strong>{a.delegated ? "Manage menu permission" : refresh || pending ? "Review setup drafts" : 'Set up with Fe3dr'}</strong>
        <span className="block text-sm">{a.running || a.paused || a.review || a.delegated ? a.status : 'Your kitchen story, dishes and photos'}</span></span>
    </button>
    <dialog ref={dialog} aria-label="Assisted setup" onClose={() => a.setOpen(false)}
      className="m-auto max-h-[90dvh] w-[min(94vw,54rem)] rounded-3xl bg-background text-foreground backdrop:bg-black/40">
      <header className="sticky top-0 z-10 bg-background p-5">
        <div className="flex items-center justify-between">
          <h2 className="text-xl font-semibold">Assisted setup</h2>
          <button type="button" aria-label="Close setup" onClick={() => a.setOpen(false)}><X /></button>
        </div>
        <progress aria-label={a.delegated ? "Menu submissions" : "Draft progress"} max={100} value={a.progress} className="mt-3 h-2 w-full accent-primary" />
        <p aria-live="polite">{a.status}</p>
      </header>
      <div className="grid gap-6 px-5 pb-6 md:grid-cols-[1fr_13rem]">
        <fieldset disabled={a.busy} className="min-w-0 space-y-4 text-sm">
          {a.error && <div role="alert">{a.error} <button type="button" className="underline" onClick={a.reload}>Reload</button></div>}
          {a.guidance && <p>{a.guidance}</p>}
          {(a.running || a.delegated) && <button type="button" className={secondary} onClick={a.reload}>Check status</button>}
          {a.running && <button type="button" className={secondary} onClick={() => a.action('pause')}>Pause and edit</button>}
          {a.delegated && <section className="space-y-3 rounded-xl border p-4">
            <h3 className="font-semibold">Automatic submission is on</h3>
            <p>{grantSummary(record)}</p>
            <p>Only verified kitchens can submit. Revoking stops future work and leaves sent dishes under review.</p>
            <button type="button" className={secondary} onClick={a.revoke}>Revoke permission</button>
          </section>}
          {a.review && a.remaining.length > 0 && <section className="space-y-3 rounded-xl border p-4">
            <h3 className="font-semibold">Let Fe3dr submit your menu?</h3>
            {a.confirming ? <>
              <p>{delegationTerms}</p>
              <ul className="divide-y">{a.remaining.map((dish, n) => <li className="py-3" key={n}>
                <strong>{dish.name} · {a.currency} {dish.price.toFixed(2)}</strong>
                <p>{details(dish)}</p><p>{dish.description}</p>
                <div className="mt-2 flex flex-wrap gap-1">{dish.photos.map(id => <Photo key={id} id={id} />)}</div>
              </li>)}</ul>
              <div className="flex flex-wrap gap-2">
                <button type="button" className={primary} onClick={() => a.authorize(refresh || pending ? undefined : apply)}>Lock menu and authorise for 7 days</button>
                <button type="button" className={secondary} onClick={() => a.setConfirming(false)}>Back</button>
              </div>
            </> : <button type="button" className={secondary} onClick={() => a.setConfirming(true)}>Review permissions</button>}
          </section>}
          {!a.confirming && <>
          {record.plan.description && <p className="rounded-xl bg-secondary p-4">{record.plan.description}</p>}
          {!a.running && <div className="flex flex-wrap gap-2">
            {a.items.map((dish, n) => <button type="button" key={n} aria-pressed={n === a.slot}
              className={n === a.slot ? primary : secondary} onClick={() => a.select(n)}>{dish.submitted ? '✓ ' : ''}{dish.name}</button>)}
            {!locked && !a.editing && a.items.length < 12 && <button type="button" className={secondary} onClick={() => a.select(a.items.length, true)}>+ Add dish</button>}
          </div>}
          {a.editing ? <>
            {a.slot === 0 && <details className="space-y-3 rounded-xl border p-3">
              <summary className="cursor-pointer font-medium">Kitchen name and opening hours · optional</summary>
              <label className="block">Kitchen name<input className={input} maxLength={80} value={a.profile.kitchen}
                onChange={e => a.setProfile({ ...a.profile, kitchen: e.target.value })} /></label>
              <div className="flex flex-wrap gap-1">{days.map((day, n) =>
                <button type="button" key={day} aria-pressed={a.profile.weekdays.includes(n)}
                  className="rounded-lg border p-2 aria-pressed:bg-primary aria-pressed:text-primary-foreground" onClick={() => a.toggleOpen(n)}>{day}</button>)}</div>
              <div className="grid grid-cols-2 gap-2">{(['open', 'close'] as const).map(key =>
                <label key={key}>{key === 'open' ? 'Open' : 'Close'}<input type="time" className={input} value={a.profile[key]}
                  onChange={e => a.setProfile({ ...a.profile, [key]: e.target.value })} /></label>)}</div>
            </details>}
            <h3 className="text-lg font-semibold">What will you serve?</h3>
            <div className="grid grid-cols-2 gap-3">
              {(['name', 'price', 'size', 'serves'] as const).map((key, n) => <label key={key}>
                {['Dish name', 'Price (' + a.currency + ')', 'Portion size', 'Serves'][n]}
                <input className={input} value={fields[key]} placeholder={['Dal', '120', '300 ml', '1'][n]}
                  maxLength={80} onChange={e => a.setFields({ ...fields, [key]: e.target.value })} />
              </label>)}
            </div>
            <p>When is it available? Leave both blank for every day.</p>
            <div className="flex flex-wrap gap-1">{days.map((day, n) =>
              <button type="button" key={day} aria-pressed={fields.days.includes(n)} className="rounded-lg border p-2 aria-pressed:bg-primary aria-pressed:text-primary-foreground" onClick={() => a.toggle(n)}>{day}</button>)}</div>
            <label className="block">Specific dates, separated by commas<input className={input} placeholder="YYYY-MM-DD" value={fields.dates}
              onChange={e => a.setFields({ ...fields, dates: e.target.value })} /></label>
            <button type="button" className={primary} onClick={a.save}>Save dish and choose photos</button>
          </> : <>
            {item && <>
              <h3 className="text-lg font-semibold">{item.name} · {a.currency} {item.price.toFixed(2)}</h3>
              <p>{details(item)}</p><p>{item.description}</p>
              <div className="flex flex-wrap gap-2">{item.photos.map(id => <div key={id}><Photo id={id} />
                {!locked && <button type="button" className="underline" onClick={() => a.photos(async () => [new FormData()], id)}>Remove</button>}</div>)}</div>
              {!locked && <>
                <button type="button" className={secondary} onClick={() => a.select(a.slot, true)}>Edit dish</button>
                {item.photos.length < 5 && <>
                  <p>Choose 1–5 food photos for {item.name}. Use one folder per dish.</p>
                  {[false, true].map(folder => <label className="block" key={String(folder)}>{folder ? 'Upload dish folder' : 'Choose photos'}
                    <input className={input} type="file" multiple accept="image/jpeg,image/png,image/webp"
                      {...(folder ? { webkitdirectory: '' } : {})} onChange={e => {
                        const files = Array.from(e.target.files ?? []).filter(f => !f.name.startsWith('.'));
                        e.target.value = '';
                        void a.photos(() => prepare(files, 5 - item.photos.length));
                      }} /></label>)}
                </>}
              </>}
            </>}
            {!locked && <>
              <label className="block">What should we highlight?
                <textarea className={input} maxLength={400} value={a.notes} onChange={e => a.setNotes(e.target.value)} /></label>
              <p>{consent}</p>
              <button type="button" disabled={!a.canRun} className={secondary} onClick={() => a.action('run')}>{a.review ? "Rewrite drafts" : a.paused ? (a.notes === record.plan.notes ? "Authorise and resume" : "Authorise and restart") : "Authorise and start"}</button>
            </>}
            {a.review && !refresh && !pending && <div><p>Fills blank kitchen details and applies any opening hours you entered. You can submit dishes yourself from Menu after approval. Finishing locks this draft.</p>
              <button type="button" className={primary} onClick={() => finished ? apply(record.plan.description) : a.action('finish', apply)}>Use drafts without delegation</button></div>}
            {refresh && !finished && a.review && <button type="button" className={primary} onClick={() => a.action('finish')}>Lock reviewed drafts</button>}
            {refresh && finished && item && !item.submitted && <>
              {a.premium && <label className="block">Reason for premium price<input className={input} value={a.reason} maxLength={400} onChange={e => a.setReason(e.target.value)} /></label>}
              <p>Photos become public when submitted. Fe3dr reviews each dish.</p>
              <button type="button" className={primary} onClick={a.submit}>{a.premium ? 'Accept repeat-order risk and submit' : 'Submit this dish for approval'}</button>
            </>}
          </>}
          </>}
          <p className="text-muted-foreground">{retention} <a className="underline" href={refresh ? '/menu?docket=1' : '/onboarding?docket=1'}>Private upload link</a></p>
        </fieldset>
        <aside className="hidden md:block"><ol className="sticky top-32 space-y-3 rounded-2xl bg-secondary p-4 text-sm">
          {a.steps.map((label, n) => <li key={n} className={a.step === n ? 'font-semibold text-primary' : ''}>{a.step > n ? '✓' : n + 1} · {label}</li>)}
        </ol></aside>
      </div>
    </dialog>
  </>;
}
