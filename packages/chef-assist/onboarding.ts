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

// Local, clearly labelled starting text. Never infer dishes or dietary claims.
export function kitchenStarter(cuisines: string[], hindi = false): Draft {
  const styles = cuisines.filter((c) => c !== 'Other').slice(0, 4).join(', ');
  return {
    description: hindi
      ? 'मेरी रसोई में आपका स्वागत है। ' + (styles ? 'यहाँ आपको ' + styles + ' के व्यंजन मिलेंगे। ' : '') + 'आज के मेन्यू से अपना पसंदीदा खाना चुनें।'
      : 'Welcome to my home kitchen. ' + (styles ? 'I offer ' + styles + ' food. ' : '') + 'Take a look at my menu and choose a dish for your next meal.',
    tags: [],
  };
}

export function validDraft(value: Draft | undefined, kitchen: boolean): value is Draft {
  return typeof value?.description === 'string' &&
    value.description.trim().length >= (kitchen ? 50 : 20) &&
    Array.isArray(value.tags) && value.tags.every((tag) => typeof tag === 'string');
}

export type ReviewWindow = {
  submitted: string;
  next?: string;
  canRemind: boolean;
  stage: number;
};
