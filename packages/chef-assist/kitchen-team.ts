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
  primary?: boolean;
  expiresAt?: string;
}

export interface Team {
  kitchens: Kitchen[];
  members: Person[];
  invites: Person[];
}

export interface TeamAction {
  action: 'start' | 'invite' | 'accept' | 'role' | 'remove' | 'leave' | 'resend' | 'revoke';
  target?: string;
  email?: string;
  role?: Kitchen['role'];
  code?: string;
}

export function activeKitchen(kitchens: Kitchen[], id: string) {
  return kitchens.find(k => id ? k.id === id : k.primary);
}

export function roleLabel(k: {role: Kitchen['role']; primary?: boolean}) {
  return k.role === 'chef' ? 'Chef' : k.primary ? 'Owner' : 'Co-owner';
}

export function personActions(person: Person): [string, TeamAction][] {
  const target = person.id;
  if (person.self) return [];
  if (person.expiresAt) return [['Resend', { action:'resend', target }], ['Revoke', { action:'revoke', target }]];
  const role = person.role === 'chef' ? 'owner' : 'chef';
  return [[role === 'owner' ? 'Make co-owner' : 'Make chef', { action:'role', role, target }], ['Remove', { action:'remove', target }]];
}

export function teamError(error: unknown) {
  const body = error as { error?: unknown; response?: {data?: {error?: unknown}} };
  const message = body?.response?.data?.error ?? body?.error;
  return typeof message === 'string' ? message : 'Could not update the team. Refresh before trying again.';
}

export const permissions = 'Chefs manage orders, menus and stock. Co-owners have full kitchen access, including payouts and team changes.';
export const teamPath = '/chef/team';

export type Activity = {pending: number; role: Kitchen['role']};
export const activityPath = '/chef/team/activity';
