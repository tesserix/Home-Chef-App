export const endpoint = '/chef/onboarding/docket';
export const days = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
export const consent = 'For 30 minutes, send dish names, first photos and notes to the AI service for kitchen and menu drafts. Leave out personal details. Nothing is published.';
export const retention = 'Private to your account. Drafts expire after 30 days without changes.';
export const currentTask = (names: string[], step: number) => ['Kitchen story', ...names, 'Review'][step] ?? 'Review';

export type Dish = {
  name: string; size: string; price: number; serves: number; days: number[]; dates: string[];
  photos: string[]; description: string; submitted: boolean;
};
export type Docket = {
  id: string; revision: number; grantId?: string; expiresAt?: string;
  state: 'editing' | 'running' | 'ready' | 'paused' | 'finished' | 'delegated' | 'expired';
  plan: Hours & { kitchen: string; currency: string; items: Dish[]; notes: string; step: number; description: string };
};
export const emptyDish = (dish?: Dish) => ({
  name: dish?.name ?? '', size: dish?.size ?? '', price: dish ? String(dish.price) : '',
  serves: String(dish?.serves ?? 1), days: dish?.days ?? [], dates: dish?.dates?.join(', ') ?? '',
});
export function parseDish(fields: ReturnType<typeof emptyDish>) {
  const dates = fields.dates.split(',').map(d => d.trim()).filter(Boolean);
  if (!fields.name.trim() || !fields.size.trim()) throw Error('Enter the dish and portion size.');
  if (!/^\d{1,7}(\.\d{1,2})?$/.test(fields.price) || Number(fields.price) <= 0 || Number(fields.price) > 1000000)
    throw Error('Enter a positive price with up to two decimal places.');
  if (!/^(?:[1-9]\d?|100)$/.test(fields.serves)) throw Error('Enter 1 to 100 servings.');
  if (dates.length > 90 || new Set(dates).size !== dates.length || dates.some(d =>
    !/^\d{4}-\d{2}-\d{2}$/.test(d) || !Number.isFinite(Date.parse(d)) || new Date(d).toISOString().slice(0, 10) !== d))
    throw Error('Use unique dates like 2027-05-24, separated by commas.');
  return { ...fields, name: fields.name.trim(), size: fields.size.trim(), price: Number(fields.price), serves: Number(fields.serves), dates };
}
export function details(item: Dish) {
  const schedule = [...(item.days ?? []).map(n => days[n]), ...(item.dates ?? [])].join(', ');
  return [item.size, 'Serves ' + item.serves, schedule || 'Every day', item.photos.length + ' photos'].join(' · ');
}

type Hours = { open: string; close: string; weekdays: number[] };
export const week = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'] as const;
export function hoursFor({ open, close, weekdays }: Hours) {
  const time = /^([01]\d|2[0-3]):[0-5]\d$/;
  if (!open && !close && !weekdays.length) return undefined;
  if (!time.test(open) || !time.test(close) || open >= close || !weekdays.length)
    throw Error('Choose opening days and hours like 09:00 to 18:00, or leave all three blank.');
  return Object.fromEntries(weekdays.map(day => [week[day]!, { open, close }]));
}

export const delegationTerms = 'For 7 days, Fe3dr may submit these locked dishes for review once your kitchen is verified. Photos become public at submission. You must explain any premium prices yourself. Revoke at any time to stop future submissions.';
export function grantSummary(d: Docket) {
  const sent = d.plan.items.filter(i => i.submitted).length;
  return `${sent} of ${d.plan.items.length} sent for approval · Permission ends ${new Date(d.expiresAt!).toLocaleString()}`;
}
