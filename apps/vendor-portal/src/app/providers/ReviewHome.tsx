import { AssistedSetup } from "@/features/onboarding/components/AssistedSetup";
import { KitchenTeam } from '@/shared/components/KitchenTeam';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient } from '@/shared/services/api-client';
import { DocumentsPage } from '@/features/documents/pages/DocumentsPage';
import { documentLabel } from '@/features/documents/hooks/useDocuments';
import { editableProfile, profileError, profileFields, type ApplicationReview, type ReviewProfile } from '../../../../../packages/chef-assist/review-profile';

export function ReviewHome({ logout }: { logout: () => Promise<void> }) {
  const [panel, setPanel] = useState<'documents' | 'profile'>();
  const [sending, setSending] = useState(false);
  const [notice, setNotice] = useState('');
  const [sent, setSent] = useState<number>();
  const { data, refetch, isError } = useQuery({
    queryKey: ['vendor-review'],
    queryFn: async () => {
      const result = await apiClient.get<ApplicationReview>('/chef/onboarding/status');
      if (result.status === 'verified') window.location.replace('/dashboard');
      if (['rejected', 'info_requested', 'in_progress'].includes(result.status)) window.location.replace('/onboarding');
      return result;
    },
    staleTime: 0,
    refetchInterval: 30000,
  });
  const review = data?.review;
  async function remind() {
    if (!review?.canRemind || sending || sent === review.stage) return;
    setSending(true);
    try {
      await apiClient.post('/chef/onboarding/remind', {});
      setSent(review.stage);
      setNotice('Reminder sent to the review team.');
    } catch {
      setNotice('Could not send a reminder. Check the latest status.');
    } finally {
      setSending(false);
      void refetch();
    }
  }
  return (
    <main className="mx-auto max-w-xl space-y-6 px-6 py-12">
      <header className="flex items-center justify-between">
          <KitchenTeam />
        <strong>Fe3dr Vendor</strong>
        <button onClick={() => void logout()}>Sign out</button>
      </header>
      <section className="space-y-4 rounded-2xl border bg-card p-6">
        <h1 className="text-2xl font-semibold">Application under review</h1>
        {data?.profile && data.country ? (
          <>
            <h2 className="break-words text-xl font-semibold">{data.profile.businessName}</h2>
            <AssistedSetup pending />
            {data.docsComplete ? (
              <p>All required documents received. Approval is still pending.</p>
            ) : (
              <>
                <p>Upload or replace these documents before we can approve your kitchen.</p>
                <ul className="list-disc pl-5">
                  {data.requiredDocsMissing?.map(type => <li key={type}>{documentLabel(type)}</li>)}
                </ul>
                {data.docsDeadlineAt && <p>Upload by {new Date(data.docsDeadlineAt).toLocaleDateString()}</p>}
              </>
            )}
            <div className="flex flex-wrap gap-3">
              <button className="rounded-full bg-primary px-5 py-3 text-primary-foreground" aria-expanded={panel === 'documents'}
                onClick={() => setPanel(panel === 'documents' ? undefined : 'documents')}>Manage documents</button>
              {data.status === 'pending_review' && (
                <button className="rounded-full border px-5 py-3" aria-expanded={panel === 'profile'}
                  onClick={() => setPanel(panel === 'profile' ? undefined : 'profile')}>Edit kitchen profile</button>
              )}
            </div>
            {panel === 'documents' && <DocumentsPage reviewCountry={data.country} />}
            {panel === 'profile' && data.status === 'pending_review' && (
              <ProfileEditor key={data.chefId} profile={data.profile} country={data.country}
                cancel={() => setPanel(undefined)} saved={() => {
                  setPanel(undefined);
                  setNotice('Kitchen profile updated.');
                  void refetch();
                }} />
            )}
          </>
        ) : <p>The original applicant can complete the checklist. Orders unlock after approval.</p>}
        {review && (
          <>
            <p>Submitted {new Date(review.submitted).toLocaleString()}</p>
            <p>We remind the team automatically at 8, 12, 18 and 28 hours. You can follow up once at each stage.</p>
            {review.canRemind && sent !== review.stage ? (
              <button className="rounded-full bg-primary px-5 py-3 text-primary-foreground" disabled={sending} onClick={remind}>
                {sending ? 'Sending…' : 'Remind team'}
              </button>
            ) : review.next ? <p>Next reminder {new Date(review.next).toLocaleString()}</p> : null}
          </>
        )}
        <p role="status">{isError ? 'Unable to refresh. Please try again.' : notice}</p>
        <button className="font-medium underline" onClick={() => void refetch()}>Check status</button>
      </section>
    </main>
  );
}

function ProfileEditor({ profile, country, saved, cancel }: {
  profile: ReviewProfile;
  country: string;
  saved: () => void;
  cancel: () => void;
}) {
  const [draft, setDraft] = useState(() => editableProfile(profile));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  async function save() {
    if (saving) return;
    const message = profileError(draft, country);
    setError(message);
    if (message) return;
    setSaving(true);
    try {
      await apiClient.put('/chef/onboarding/profile', draft);
      saved();
    } catch (err) {
      const reason = (err as { error?: unknown })?.error;
      setError(typeof reason === 'string' ? reason : 'Could not save. Please try again.');
    } finally {
      setSaving(false);
    }
  }
  return (
    <form className="space-y-4" onSubmit={e => { e.preventDefault(); void save(); }}>
      <p>Changes update the existing application without restarting review.</p>
      {profileFields.map(([name, label, min, max]) => {
        const props = {
          name, className: 'input-base mt-1 w-full', value: draft[name],
          disabled: saving, minLength: min, maxLength: max, required: min > 0,
        };
        return (
          <label key={name} className="block text-sm font-medium">
            {label}
            {name === 'description'
              ? <textarea {...props} rows={5} onChange={e => setDraft({ ...draft, [name]: e.target.value })} />
              : <input {...props} onChange={e => setDraft({ ...draft, [name]: e.target.value })} />}
            {name === 'description' && <span>{draft.description.length} / 500 characters · minimum 50</span>}
          </label>
        );
      })}
      {error && <p role="alert">{error}</p>}
      <div className="flex flex-wrap gap-4">
        <button className="rounded-full bg-primary px-5 py-3 text-primary-foreground" disabled={saving}>
          {saving ? 'Saving…' : 'Save changes'}
        </button>
        <button type="button" disabled={saving} onClick={cancel}>Cancel</button>
      </div>
    </form>
  );
}
