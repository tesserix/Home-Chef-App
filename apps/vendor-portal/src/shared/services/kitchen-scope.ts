export function kitchenPath(path: string, id: string) {
  if (!id || !path.startsWith('/chef/') || path.split('?')[0] === '/chef/team') return path;
  return path + (path.includes('?') ? '&' : '?') + 'kitchenId=' + encodeURIComponent(id);
}

export function canOpen(role: string, path: string) {
  return role === 'owner' || /^\/(orders|menu|capacity)(\/|$)/.test(path);
}

export interface Kitchen {
  id: string;
  name: string;
  role: 'owner' | 'chef';
  primary: boolean;
  verified: boolean;
}

export interface Person {
  id: string;
  email: string;
  role: Kitchen['role'];
  self: boolean;
  expiresAt?: string;
}

export interface Team {
  kitchens: Kitchen[];
  members: Person[];
  invites: Person[];
}
