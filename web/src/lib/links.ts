import type { Shared } from './api';
import { dayOf } from './format';

export const url = (l: Pick<Shared, 'id'>) => `${location.origin}/s/${l.id}`;
/** What a visitor can do with the link. */
export const can = (l: Pick<Shared, 'access'>) => ({ read: 'See and download', both: 'See, download and add files', add: 'Only add files' })[l.access];
export const until = (l: Pick<Shared, 'ends'>) => (l.ends ? `ends on ${dayOf(l.ends)}` : 'has no end');
