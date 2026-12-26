export function menuCalendar(now: Date, timeZone?: string): string[] {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone, year: 'numeric', month: '2-digit', day: '2-digit',
  }).formatToParts(now);
  const get = (type: string) => Number(parts.find(part => part.type === type)?.value);
  const start = Date.UTC(get('year'), get('month') - 1, get('day'));
  return Array.from({ length: 14 }, (_, i) => new Date(start + i * 86400000).toISOString().slice(0, 10));
}

type MenuDay = {
  date: string;
  isPublished: boolean;
  items: { name: string; slot: string; variant: string; price: number }[];
};

export function menuSaved(expected: MenuDay, days: MenuDay[]): boolean {
  const day = days.find(d => d.date === expected.date);
  if (!day || day.isPublished !== expected.isPublished || !day.items) return false;
  const dishes = (d: MenuDay) => d.items.map(item =>
    JSON.stringify([item.name, item.slot, item.variant, item.price])).sort();
  return JSON.stringify(dishes(day)) === JSON.stringify(dishes(expected));
}
