import { ArrowRight, Truck } from 'lucide-react';
import { useSearchParams } from 'react-router';
import { useAuth } from '@/app/providers/AuthProvider';

export default function LoginPage() {
  const { login } = useAuth();
  const [params] = useSearchParams();
  return (
    <main className="grid min-h-screen place-items-center bg-stone-50 px-6 py-12 text-stone-900">
      <section className="w-full max-w-md rounded-3xl border border-stone-200 bg-white p-8 shadow-sm">
        <div className="flex items-center gap-3 font-semibold">
          <Truck className="text-emerald-800" aria-hidden="true" /> Fe3dr Delivery
        </div>
        <h1 className="mt-10 text-3xl font-bold tracking-tight">Driver sign-in</h1>
        <p className="mt-3 text-stone-600">Use your driver account to manage pickups and deliveries.</p>
        {params.has('error') && <p role="alert" className="mt-4 text-red-700">Sign-in was interrupted. Please try again.</p>}
        <button type="button" onClick={() => void login()} className="mt-8 flex w-full items-center justify-center gap-3 rounded-xl bg-emerald-800 px-5 py-4 font-semibold text-white hover:bg-emerald-900">
          Continue with Google <ArrowRight size={18} aria-hidden="true" />
        </button>
      </section>
    </main>
  );
}
