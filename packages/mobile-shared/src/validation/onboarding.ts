import { getPhoneRule } from './phone';

export type Market = 'IN' | 'AU' | 'NZ';

export function deviceMarket(zone?: string, locale?: string): Market {
  if (zone === undefined) {
    try {
      const local = Intl.DateTimeFormat().resolvedOptions();
      zone = local.timeZone;
      locale = local.locale;
    } catch {
      return 'IN';
    }
  }
  if (zone.startsWith('Australia/') || zone === 'Antarctica/Macquarie') return 'AU';
  if (zone === 'Pacific/Auckland' || zone === 'Pacific/Chatham') return 'NZ';
  if (zone === 'Asia/Kolkata' || zone === 'Asia/Calcutta') return 'IN';
  const region = locale?.split(/[-_]/).find((part) => part === 'AU' || part === 'NZ');
  return region === 'AU' || region === 'NZ' ? region : 'IN';
}

export function nationalPhone(raw: string, market: Market) {
  const rule = getPhoneRule(market);
  let digits = raw.replace(/\D/g, '');
  if (raw.trim().startsWith(rule.dialCode)) digits = digits.slice(rule.dialCode.length - 1);
  if (market !== 'IN') digits = digits.replace(/^0/, '');
  return digits;
}

type Place = Partial<
  Record<
    | 'isoCountryCode'
    | 'streetNumber'
    | 'street'
    | 'city'
    | 'district'
    | 'subregion'
    | 'region'
    | 'postalCode',
    string | null
  >
>;
export function detectedAddress(place: Place) {
  const country = place.isoCountryCode?.toUpperCase();
  if (country !== 'AU' && country !== 'NZ' && country !== 'IN') return null;
  return {
    country: country as Market,
    street: [place.streetNumber, place.street].filter(Boolean).join(' '),
    city: (country === 'IN' ? place.city : place.district) || place.city || place.subregion || '',
    state: place.region || '',
    postcode: place.postalCode || '',
  };
}

type LocationAPI = {
  requestForegroundPermissionsAsync(): Promise<{ granted: boolean }>;
  getForegroundPermissionsAsync(): Promise<{ granted: boolean }>;
  getCurrentPositionAsync(options: {
    accuracy: number;
  }): Promise<{ coords: { latitude: number; longitude: number } }>;
  reverseGeocodeAsync(coords: { latitude: number; longitude: number }): Promise<Place[]>;
};

// Never prompt on mount. Ask only when the user chooses the location shortcut.
export async function locateAddress(location: LocationAPI, request = false) {
  const permission = await (request
    ? location.requestForegroundPermissionsAsync()
    : location.getForegroundPermissionsAsync());
  if (!permission.granted) return null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  async function read() {
    const { coords } = await location.getCurrentPositionAsync({ accuracy: request ? 4 : 3 });
    const [place] = await location.reverseGeocodeAsync(coords);
    const address = place && detectedAddress(place);
    return address ? { ...address, latitude: coords.latitude, longitude: coords.longitude } : null;
  }
  try {
    return await Promise.race([
      read(),
      new Promise<null>((resolve) => {
        timer = setTimeout(() => resolve(null), 10000);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}
