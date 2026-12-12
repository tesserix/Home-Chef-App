import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, expect, it, vi } from 'vitest';
import { StepPayoutDetails } from './StepPayoutDetails';
import { apiClient } from '@/shared/services/api-client';
vi.mock('@/shared/services/api-client', () => ({ apiClient: {post: vi.fn()} }));
vi.mock('sonner', () => ({toast:{error:vi.fn(),success:vi.fn()}}));
(globalThis as typeof globalThis & {IS_REACT_ACT_ENVIRONMENT: boolean}).IS_REACT_ACT_ENVIRONMENT=true;
let root:ReturnType<typeof createRoot>;let container:HTMLDivElement;
afterEach(async()=>{if(root)await act(async()=>root.unmount());container?.remove();vi.clearAllMocks();localStorage.clear()});
it.each(['AU','NZ'])('uses hosted Stripe onboarding instead of IFSC for %s',async(country)=>{
 container=document.createElement('div');document.body.append(container);root=createRoot(container);
 const complete=vi.fn();
 await act(async()=>root.render(<StepPayoutDetails country={country} onComplete={complete} onBack={vi.fn()}/>));
 expect(container.textContent).toContain('Stripe');expect(container.querySelectorAll('input')).toHaveLength(0);
 vi.mocked(apiClient.post).mockResolvedValueOnce({});
 await act(async()=>{(container.querySelector('[aria-label="Check payout readiness"]') as HTMLButtonElement).click()});
 expect(apiClient.post).toHaveBeenCalledWith('/driver/onboarding/payout',{payoutMethod:'stripe'});
 expect(complete).toHaveBeenCalledOnce();
});
it('preserves progress when Stripe is not configured',async()=>{
 container=document.createElement('div');document.body.append(container);root=createRoot(container);const complete=vi.fn();
 await act(async()=>root.render(<StepPayoutDetails country="AU" onComplete={complete} onBack={vi.fn()}/>));
 vi.mocked(apiClient.post).mockRejectedValueOnce(new Error('Stripe awaiting configuration'));
 await act(async()=>{(container.querySelector('[aria-label="Check payout readiness"]') as HTMLButtonElement).click()});
 expect(complete).not.toHaveBeenCalled();expect(container.textContent).toContain('Stripe awaiting configuration');
});
