import type { ReviewWindow } from './onboarding';

export const profileFields = [
  ['businessName', 'Kitchen name', 3, 120],
  ['description', 'Kitchen description', 50, 500],
  ['addressLine1', 'Street address', 3, 250],
  ['addressLine2', 'Unit or apartment (optional)', 0, 250],
  ['city', 'City or suburb', 2, 100],
  ['state', 'State or region', 2, 100],
  ['postalCode', 'Postcode', 4, 6],
] as const;

export type ReviewProfile = Record<(typeof profileFields)[number][0], string>;

export interface ApplicationReview {
  status: string;
  chefId: string | null;
  country?: string;
  profile?: ReviewProfile | null;
  review?: ReviewWindow | null;
  docsComplete?: boolean;
  docsDeadlineAt?: string | null;
  requiredDocsMissing?: string[];
}

// Status also contains personal and account data. Only send the editable fields.
export function editableProfile(profile: ReviewProfile): ReviewProfile {
  return Object.fromEntries(profileFields.map(([key]) => [key, profile[key] ?? ''])) as ReviewProfile;
}

export function profileError(profile: ReviewProfile, country: string) {
  for (const [key, label, min, max] of profileFields) {
    const length = Array.from(profile[key].trim()).length;
    if (key === 'postalCode') {
      const digits = country === 'IN' ? 6 : 4;
      if (length !== digits || !/^\d+$/.test(profile[key].trim())) return 'Enter a ' + digits + '-digit postcode.';
    } else if (length < min || length > max) {
      return label + ' must be ' + min + '–' + max + ' characters.';
    }
  }
  return '';
}
