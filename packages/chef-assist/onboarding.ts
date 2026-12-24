export type Draft = { description: string; tags: string[] };
export type Context = {
  vertical: 'customer' | 'vehicle' | 'staff' | 'kitchen' | 'bakery' | 'mixed';
  cuisines?: string[];
  option?: string;
};
export function choices({ vertical, option, cuisines }: Context) {
  return vertical === 'vehicle' || vertical === 'staff'
    ? { vertical, option }
    : { vertical, cuisines };
}
export function uniqueTags(
  tags: string[],
  current: string[],
  allowed?: readonly string[],
) {
  const seen = new Set(current.map((t) => t.toLowerCase()));
  return tags.filter((tag) => {
    const key = tag.toLowerCase();
    if (seen.has(key) || (allowed && !allowed.includes(tag))) return false;
    seen.add(key);
    return true;
  });
}
