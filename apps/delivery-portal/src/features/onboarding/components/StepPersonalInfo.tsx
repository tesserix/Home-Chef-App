import { useState, useEffect } from 'react';
import { Bike, Car, CheckCircle, AlertCircle, Loader2 } from 'lucide-react';
import { apiClient } from '@/shared/services/api-client';
import { toast } from 'sonner';
import { getCachedFormData, setCachedFormData } from '@/shared/utils/form-cache';

const vehicleTypes = [
  { value: 'bicycle', label: 'Bicycle', icon: Bike },
  { value: 'scooter', label: 'Scooter/Motorcycle', icon: Bike },
  { value: 'car', label: 'Car', icon: Car },
];

interface PersonalInfoData {
 country: string;
 state: string;
  city: string;
  emergencyContact: string;
  emergencyPhone: string;
  dateOfBirth: string;
  vehicleType: string;
  referralCode: string;
}

interface StepPersonalInfoProps {
  initialData?: Partial<PersonalInfoData>;
  onComplete: () => void;
}

export function StepPersonalInfo({ initialData, onComplete }: StepPersonalInfoProps) {
  const cached = getCachedFormData('personal');

  const [form, setForm] = useState<PersonalInfoData>({
 country: cached?.country ?? initialData?.country ?? 'IN',
 state: cached?.state ?? initialData?.state ?? '',
    city: cached?.city ?? initialData?.city ?? '',
    emergencyContact: cached?.emergencyContact ?? initialData?.emergencyContact ?? '',
    emergencyPhone: cached?.emergencyPhone ?? initialData?.emergencyPhone ?? '',
    dateOfBirth: cached?.dateOfBirth ?? initialData?.dateOfBirth ?? '',
    vehicleType: cached?.vehicleType ?? initialData?.vehicleType ?? '',
    referralCode: cached?.referralCode ?? initialData?.referralCode ?? '',
  });
  const [submitting, setSubmitting] = useState(false);
  const [referralStatus, setReferralStatus] = useState<'idle' | 'validating' | 'valid' | 'invalid'>('idle');
  const [referrerName, setReferrerName] = useState('');

  const [regions,setRegions]=useState<Array<{code:string;name:string}>>([]);
  const [regionError,setRegionError]=useState(false);
  const [attempt,setAttempt]=useState(0);
  useEffect(()=>{
    let active=true;setRegions([]);setRegionError(false);
    apiClient.get<{data:Array<{code:string;name:string}>}>(`/locations/countries/${form.country}/states`).then(result=>{if(active)setRegions(result.data)}).catch(()=>{if(active)setRegionError(true)});
    return()=>{active=false};
  },[form.country,attempt]);
  // Cache form data on every change
  useEffect(() => {
    setCachedFormData('personal', form as unknown as Record<string, string>);
  }, [form]);

  const updateField = (field: keyof PersonalInfoData, value: string) => {
    setForm((prev) => ({ ...prev, [field]: value }));
    if (field === 'referralCode') {
      setReferralStatus('idle');
      setReferrerName('');
    }
  };

  const validateReferral = async () => {
    if (!form.referralCode.trim()) return;
    setReferralStatus('validating');
    try {
      const result = await apiClient.post<{ valid: boolean; referrerName: string }>(
        '/driver/referral/validate',
        { code: form.referralCode }
      );
      if (result.valid) {
        setReferralStatus('valid');
        setReferrerName(result.referrerName);
      } else {
        setReferralStatus('invalid');
      }
    } catch {
      setReferralStatus('invalid');
    }
  };

  const handleSubmit = async () => {
    if (!form.city.trim() || !form.emergencyContact.trim() || !form.emergencyPhone.trim() || !form.vehicleType) {
      toast.error('Please fill in all required fields');
      return;
    }

    setSubmitting(true);
    try {
      await apiClient.post('/driver/onboarding/personal', {
        country: form.country,
 state: form.state,
 city: form.city,
        emergencyContact: form.emergencyContact,
        emergencyPhone: form.emergencyPhone,
        dateOfBirth: form.dateOfBirth || undefined,
        vehicleType: form.vehicleType,
        referralCode: form.referralCode || undefined,
      });
      // Keep the draft in localStorage until the whole application is
      // submitted — clearing it here is what made the form go blank when the
      // driver later edited this step from the Review screen.
      toast.success('Personal info saved');
      onComplete();
    } catch {
      toast.error('Failed to save. Please try again.');
    } finally {
      setSubmitting(false);
    }
  };

  const isValid = form.city.trim() && form.emergencyContact.trim() && form.emergencyPhone.trim() && form.vehicleType;

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-foreground">Personal Information</h2>
        <p className="mt-1 text-sm text-muted-foreground">Tell us about yourself to get started</p>
      </div>

      <div className="space-y-4">
        <div><label htmlFor="driver-country">Country</label><select id="driver-country" value={form.country} onChange={e=>setForm(prev=>({...prev,country:e.target.value,state:''}))} className="w-full rounded-lg border px-3 py-3"><option value="IN">India</option><option value="AU">Australia</option><option value="NZ">New Zealand</option></select></div>
        <div><label htmlFor="driver-region">State or region</label><select id="driver-region" value={form.state} onChange={e=>updateField('state',e.target.value)} className="w-full rounded-lg border px-3 py-3"><option value="">Select state or region</option>{regions.map(region=><option key={region.code} value={region.code}>{region.name}</option>)}</select>{regionError && <button type="button" onClick={()=>setAttempt(v=>v+1)}>Could not load regions. Retry</button>}</div>
        <div>
          <label htmlFor="onboarding-city" className="block text-sm font-medium text-foreground mb-1.5">
            City <span aria-hidden="true" className="text-muted-foreground">*</span>
          </label>
          <input
            id="onboarding-city"
            type="text"
            autoComplete="address-level2"
            required
            aria-required="true"
            value={form.city}
            onChange={(e) => updateField('city', e.target.value)}
            placeholder="Enter your city"
            className="w-full rounded-lg border border-border bg-background px-3 py-2.5 text-sm text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none focus:ring-1 focus:ring-primary"
          />
        </div>

        <div>
          <label htmlFor="onboarding-emergency-name" className="block text-sm font-medium text-foreground mb-1.5">
            Emergency Contact Name <span aria-hidden="true" className="text-muted-foreground">*</span>
          </label>
          <input
            id="onboarding-emergency-name"
            type="text"
            autoComplete="name"
            required
            aria-required="true"
            value={form.emergencyContact}
            onChange={(e) => updateField('emergencyContact', e.target.value)}
            placeholder="Full name"
            className="w-full rounded-lg border border-border bg-background px-3 py-2.5 text-sm text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none focus:ring-1 focus:ring-primary"
          />
        </div>

        <div>
          <label htmlFor="onboarding-emergency-phone" className="block text-sm font-medium text-foreground mb-1.5">
            Emergency Phone <span aria-hidden="true" className="text-muted-foreground">*</span>
          </label>
          <input
            id="onboarding-emergency-phone"
            type="tel"
            autoComplete="tel"
            inputMode="tel"
            required
            aria-required="true"
            value={form.emergencyPhone}
            onChange={(e) => updateField('emergencyPhone', e.target.value)}
            placeholder="+91 9876543210"
            className="w-full rounded-lg border border-border bg-background px-3 py-2.5 text-sm text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none focus:ring-1 focus:ring-primary"
          />
        </div>

        <div>
          <label htmlFor="onboarding-dob" className="block text-sm font-medium text-foreground mb-1.5">Date of Birth</label>
          <input
            id="onboarding-dob"
            type="date"
            autoComplete="bday"
            value={form.dateOfBirth}
            onChange={(e) => updateField('dateOfBirth', e.target.value)}
            className="w-full rounded-lg border border-border bg-background px-3 py-2.5 text-sm text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none focus:ring-1 focus:ring-primary"
          />
        </div>

        <div role="radiogroup" aria-labelledby="onboarding-vehicle-type-label">
          <span id="onboarding-vehicle-type-label" className="block text-sm font-medium text-foreground mb-3">
            Vehicle Type <span aria-hidden="true" className="text-muted-foreground">*</span>
          </span>
          <div className="grid grid-cols-3 gap-3">
            {vehicleTypes.map((type) => {
              const Icon = type.icon;
              const isSelected = form.vehicleType === type.value;
              return (
                <button
                  key={type.value}
                  type="button"
                  role="radio"
                  aria-checked={isSelected}
                  onClick={() => updateField('vehicleType', type.value)}
                  className={`flex flex-col items-center gap-2 rounded-xl border-2 p-4 transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 ${
                    isSelected
                      ? 'border-primary bg-primary/5 text-primary'
                      : 'border-border hover:border-primary/30'
                  }`}
                >
                  <Icon aria-hidden="true" className="h-6 w-6" />
                  <span className="text-xs font-medium">{type.label}</span>
                </button>
              );
            })}
          </div>
        </div>

        <div>
          <label htmlFor="onboarding-referral-code" className="block text-sm font-medium text-foreground mb-1.5">Referral Code</label>
          <div className="flex gap-2">
            <input
              id="onboarding-referral-code"
              type="text"
              value={form.referralCode}
              onChange={(e) => updateField('referralCode', e.target.value)}
              placeholder="Enter referral code (optional)"
              className="flex-1 rounded-lg border border-border bg-background px-3 py-2.5 text-sm text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none focus:ring-1 focus:ring-primary"
            />
            <button
              type="button"
              onClick={validateReferral}
              disabled={!form.referralCode.trim() || referralStatus === 'validating'}
              className="rounded-lg border border-border px-4 py-2.5 text-sm font-medium text-foreground hover:bg-secondary disabled:opacity-50"
            >
              {referralStatus === 'validating' ? (
                <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
              ) : (
                'Validate'
              )}
            </button>
          </div>
          {referralStatus === 'valid' && (
            <p className="mt-1.5 flex items-center gap-1 text-sm text-herb">
              <CheckCircle className="h-4 w-4" aria-hidden="true" />
              Referred by {referrerName}
            </p>
          )}
          {referralStatus === 'invalid' && (
            <p className="mt-1.5 flex items-center gap-1 text-sm text-destructive">
              <AlertCircle className="h-4 w-4" aria-hidden="true" />
              Invalid referral code
            </p>
          )}
        </div>
      </div>

      <button
        type="button"
        onClick={handleSubmit}
        disabled={submitting || !isValid}
        className="w-full rounded-xl bg-primary px-4 py-3 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
      >
        {submitting ? 'Saving...' : 'Continue'}
      </button>
    </div>
  );
}
