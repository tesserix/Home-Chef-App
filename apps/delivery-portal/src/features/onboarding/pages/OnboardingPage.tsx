import { useState, useEffect, useCallback } from 'react';
import { useNavigate } from 'react-router';
import { Truck, Loader2 } from 'lucide-react';
import { apiClient } from '@/shared/services/api-client';
import { clearAllFormCache, clearStepCache, getCachedFormData } from '@/shared/utils/form-cache';
import { StepPayoutDetails } from '../components/StepPayoutDetails';
import { StepProgress } from '../components/StepProgress';
import { StepPersonalInfo } from '../components/StepPersonalInfo';
import { StepVehicleDetails } from '../components/StepVehicleDetails';
import { StepDocuments } from '../components/StepDocuments';
import { StepSubscriptionPlan } from '../components/StepSubscriptionPlan';
import { StepReview } from '../components/StepReview';

interface OnboardingStatusResponse {
  step: number;
  status: string;
  profile?: Record<string, unknown>;
  documentCount?: number;
  payoutMethodSet?: boolean;
}

export default function OnboardingPage() {
  const navigate = useNavigate();
  const [currentStep, setCurrentStep] = useState(1);
  const [loading, setLoading] = useState(true);
  const [profileData, setProfileData] = useState<Record<string, unknown>>({});
  // True while the driver is editing a single step reached via "Edit" on the
  // Review screen — used to send them back to Review after they save.
  const [returnToReview, setReturnToReview] = useState(false);

  const refreshProfile = useCallback(async () => {
    try {
      const status = await apiClient.get<OnboardingStatusResponse>(
        '/driver/onboarding/status'
      );
      if (status.profile) {
        setProfileData(status.profile);
      }
      return status;
    } catch {
      return null;
    }
  }, []);

  useEffect(() => {
    const checkStatus = async () => {
      try {
        const status = await apiClient.get<OnboardingStatusResponse>(
          '/driver/onboarding/status'
        );

        if (status.status === 'approved') {
          clearAllFormCache();
          navigate('/dashboard', { replace: true });
          return;
        }

        if (status.status === 'submitted' || status.status === 'in_review') {
          clearAllFormCache();
          navigate('/onboarding/status', { replace: true });
          return;
        }

        // Rejected: allow driver to resume editing (don't redirect to status page)

        // Resume from current step (for rejected, let them start from step 1 to fix)
        if (status.status === 'rejected') {
          setCurrentStep(1);
        } else if (new URLSearchParams(window.location.search).has('done') || new URLSearchParams(window.location.search).has('refresh')) {
 setCurrentStep(4);
 } else if (status.step && status.step > 0) {
          setCurrentStep(Math.min(status.step, 5));
        }

        if (status.profile) {
          setProfileData(status.profile);
        }
      } catch {
        // Not started — stay at step 1
      } finally {
        setLoading(false);
      }
    };

    checkStatus();
  }, [navigate]);

  const goToStep = (step: number) => {
    setCurrentStep(step);
  };

  // Jump to a step from the Review screen to fix something. Unlike plain
  // back-navigation, this remembers to return the driver to Review after they
  // save, and refreshes the server profile as a fallback data source in case
  // the local draft is unavailable (e.g. storage disabled).
  const editFromReview = (step: number) => {
    setReturnToReview(true);
    setCurrentStep(step);
    void refreshProfile();
  };

  const handleStepComplete = async (stepNumber: number) => {
    // Refresh profile data from server after each step save
    // This ensures vehicleType and other fields are up-to-date for subsequent steps
    const status = await refreshProfile();

    if (stepNumber === 1) {
      // The vehicle step's draft (make/model/registration/etc.) only applies to
      // one vehicle type. If the driver switched type on the personal step, drop
      // just that draft so it re-seeds cleanly; otherwise keep it so their
      // entered details survive an edit-from-review round trip.
      const newType =
        (status?.profile as Record<string, string> | undefined)?.vehicleType ??
        getCachedFormData('personal')?.vehicleType;
      const cachedVehicleType = getCachedFormData('vehicle')?.vehicleType;
      if (cachedVehicleType && newType && cachedVehicleType !== newType) {
        clearStepCache('vehicle');
      }
    }

    // If the driver came here from Review to edit one step, send them straight
    // back to Review after saving instead of marching them forward through
    // every remaining step again.
    if (returnToReview) {
      setReturnToReview(false);
      setCurrentStep(5);
      return;
    }

    if (currentStep < 5) {
      setCurrentStep((prev) => prev + 1);
    }
  };

  const handleSubmitComplete = () => {
    clearAllFormCache();
    navigate('/onboarding/status', { replace: true });
  };

  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background">
        <Loader2 className="h-8 w-8 animate-spin text-primary" aria-hidden="true" />
      </div>
    );
  }

  const vehicleType = (profileData as Record<string, string>)?.vehicleType ?? '';

  return (
    <div className="flex min-h-screen flex-col bg-background">
      {/* Header */}
      <header className="border-b border-border bg-card px-4 py-4">
        <div className="mx-auto flex max-w-2xl items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-primary">
            <Truck className="h-5 w-5 text-primary-foreground" aria-hidden="true" />
          </div>
          <div>
            <h1 className="text-lg font-medium text-foreground">Become a Delivery Partner</h1>
            <p className="text-xs text-muted-foreground">Complete your profile to start delivering</p>
          </div>
        </div>
      </header>

      {/* Content */}
      <div className="mx-auto w-full max-w-2xl flex-1 px-4 py-6">
        {/* Step Progress */}
        <div className="mb-8">
          <StepProgress currentStep={currentStep} />
        </div>

        {/* Step Content */}
        <div className="rounded-2xl border border-border bg-card p-6">
          {currentStep === 1 && (
            <StepPersonalInfo
              initialData={profileData as Record<string, string>}
              onComplete={() => handleStepComplete(1)}
            />
          )}
          {currentStep === 2 && (
            <StepVehicleDetails
              initialData={profileData as Record<string, string>}
              onComplete={() => handleStepComplete(2)}
              onBack={() => goToStep(1)}
            />
          )}
          {currentStep === 3 && (
            <StepDocuments
              vehicleType={vehicleType}
              onComplete={() => handleStepComplete(3)}
              onBack={() => goToStep(2)}
            />
          )}
          {currentStep === 4 && (
            profileData.country === 'AU' || profileData.country === 'NZ' ? <StepPayoutDetails country={String(profileData.country)} onComplete={() => handleStepComplete(4)} onBack={() => goToStep(3)} /> : <StepSubscriptionPlan onComplete={() => handleStepComplete(4)} onBack={() => goToStep(3)} />
          )}
          {currentStep === 5 && (
            <StepReview
              onComplete={handleSubmitComplete}
              onBack={() => goToStep(4)}
              onGoToStep={editFromReview}
            />
          )}
        </div>
      </div>
    </div>
  );
}
