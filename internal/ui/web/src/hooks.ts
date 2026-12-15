import type { Reroute } from '@sveltejs/kit/hooks';
import { mountedRoute } from '#lib/apps/mount.js';

// An app opened through a route keeps the route's address in the browser;
// only the page the router renders changes.
export const reroute: Reroute = ({ url }) => mountedRoute(url.pathname);
