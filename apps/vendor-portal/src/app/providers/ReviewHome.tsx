import { KitchenTeam } from '@/shared/components/KitchenTeam';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient } from '@/shared/services/api-client';
import type { ReviewWindow } from '../../../../../packages/chef-assist/onboarding';

export function ReviewHome({ logout }: { logout: () => Promise<void> }) {
  const [sending, setSending] = useState(false);
  const [notice, setNotice] = useState('');
  const [sent, setSent] = useState<number>();
  const { data, refetch, isError } = useQuery({
    queryKey: ['vendor-review'],
    queryFn: async () => {
      const result = await apiClient.get<{ status: string; review?: ReviewWindow }>('/chef/onboarding/status');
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
        <p>Reviews usually take 24–48 hours. You can edit your kitchen, add dishes and manage orders once approved.</p>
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
