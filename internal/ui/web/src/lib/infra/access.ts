import { can } from '#lib/session.svelte.js';
import { ownedElsewhere, type Resource } from './kinds.js';

/** Whether this person may change a resource here: edit rights, and not
 * made by a deployment or a workflow. */
export const writable = (r: Resource) => can('edit') && !ownedElsewhere(r);
