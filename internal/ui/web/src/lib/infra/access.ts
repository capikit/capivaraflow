import { can } from '#lib/session.svelte.js';
import { ownedElsewhere, type Resource } from './kinds.js';

/** Whether this person may change a resource here: edit rights, and not
 * made by a deployment or a workflow. */
export const writable = (r: Resource) => can('edit') && !ownedElsewhere(r);

/** Whether this person may delete a resource here. A deployment's pod may be
 * deleted (the deployment puts a new one in its place); what a workflow
 * declares is deleted in the workflow. */
export const deletable = (r: Resource) => can('edit') && !r.meta?.managedBy && (writable(r) || isPodOfDeployment(r));

const isPodOfDeployment = (r: Resource) => r.kind === 'pod' && !!r.meta?.owner?.startsWith('deployment/');
