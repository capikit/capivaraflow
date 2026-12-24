/**
 * Brand logos of the products integration steps talk to, from simple-icons
 * (CC0). A step type names its logo by slug (NodeType.brand, or brandBy for
 * one picked by a setting); a slug missing here falls back to the type's
 * Lucide icon. Icons are imported one by one so the bundle carries only
 * these. A Go test (internal/nodes/brand_test.go) checks that every brand a
 * built-in step or official module declares has an entry here.
 */
import {
	siAirtable,
	siAnsible,
	siAsana,
	siBrevo,
	siCalendly,
	siClickup,
	siDeepl,
	siDiscord,
	siDocker,
	siDropbox,
	siElevenlabs,
	siFacebook,
	siGit,
	siGitea,
	siGithub,
	siGitlab,
	siGmail,
	siGooglecalendar,
	siGoogle,
	siGoogledocs,
	siGoogledrive,
	siGooglesheets,
	siGoogletasks,
	siHubspot,
	siInstagram,
	siJenkins,
	siJira,
	siLinear,
	siMailchimp,
	siMercadopago,
	siMongodb,
	siMysql,
	siNotion,
	siPagerduty,
	siPostgresql,
	siRedis,
	siSentry,
	siShopify,
	siStripe,
	siTelegram,
	siTodoist,
	siTrello,
	siTypeform,
	siWhatsapp,
	siX,
	siYoutube,
	siZendesk
} from 'simple-icons';
import type { NodeType } from './types';
import { aiBrands } from './ai-brands';

/** A logo: its name, its path and the size of the square it is drawn on (24 unless box says). */
export interface Brand {
	title: string;
	path: string;
	/** how the path fills its holes ('evenodd' for logos drawn that way) */
	rule?: 'evenodd' | 'nonzero';
	box?: number;
	/** the product's own colour, without the # */
	hex?: string;
}

// simple-icons has no OpenAI logo; the AI providers' set has one.
const siOpenai: Brand = {
	title: 'OpenAI',
	path: aiBrands.openai.paths[0].d,
	rule: aiBrands.openai.paths[0].rule
};

// simple-icons does not carry these four; they come from Ionicons
// (https://github.com/ionic-team/ionicons, MIT License, (c) Ionic).
const siAmazon: Brand = {
	title: 'Amazon',
	hex: 'FF9900',
	box: 512,
	path: 'M48.48 378.73a300.5 300.5 0 0 0 152.89 95.92 262.57 262.57 0 0 0 159.3-17.25 225.5 225.5 0 0 0 66.79-47 6.36 6.36 0 0 0-2-8.53 11.76 11.76 0 0 0-8-.05 402 402 0 0 1-116.55 39.34 358.1 358.1 0 0 1-127.29-8.83 446.7 446.7 0 0 1-119.1-60.49 5 5 0 0 0-6.06 6.9Z M387.15 388.44a168.1 168.1 0 0 1 48.94-2.23l.67.13a10 10 0 0 1 7.37 12.05A204.7 204.7 0 0 1 429 444.47a2.55 2.55 0 0 0 1.66 3.18 2.51 2.51 0 0 0 2.23-.37A83.31 83.31 0 0 0 464 382.86a12.44 12.44 0 0 0-10.22-13.22A95.75 95.75 0 0 0 384.91 384a2.55 2.55 0 0 0-.57 3.55 2.52 2.52 0 0 0 2.81.89M304.24 324.92a164 164 0 0 1-28.92 25.3A135.16 135.16 0 0 1 208.63 369a99.5 99.5 0 0 1-57.49-19.85 97.25 97.25 0 0 1-27.36-100.28 112.35 112.35 0 0 1 65.3-69.06 367.7 367.7 0 0 1 104.7-15.55V127A37.82 37.82 0 0 0 261 94.72a59.9 59.9 0 0 0-31.17 4.08 48.89 48.89 0 0 0-27.13 34.67 12 12 0 0 1-12.58 6.72l-50.9-4.5a11.38 11.38 0 0 1-8.38-10.16 103.66 103.66 0 0 1 36.61-63.45A143.86 143.86 0 0 1 257.85 32a146.24 146.24 0 0 1 84.27 27.67 86.82 86.82 0 0 1 30.7 70.22V258.8a84.5 84.5 0 0 0 8 31.28l15.87 23.23a13 13 0 0 1 0 11.23l-46.99 39.71a12.5 12.5 0 0 1-12.68-.44 245 245 0 0 1-32.78-38.89m-10.6-116.83a257.7 257.7 0 0 0-44 2.89A63 63 0 0 0 208 242.54a63 63 0 0 0 3.07 54 40.6 40.6 0 0 0 47.11 12.19 78.61 78.61 0 0 0 35.46-55.58z'
};
const siLinkedIn: Brand = {
	title: 'LinkedIn',
	hex: '0A66C2',
	box: 512,
	path: 'M444.17 32H70.28C49.85 32 32 46.7 32 66.89v374.72C32 461.91 49.85 480 70.28 480h373.78c20.54 0 35.94-18.21 35.94-38.39V66.89C480.12 46.7 464.6 32 444.17 32m-273.3 373.43h-64.18V205.88h64.18ZM141 175.54h-.46c-20.54 0-33.84-15.29-33.84-34.43 0-19.49 13.65-34.42 34.65-34.42s33.85 14.82 34.31 34.42c-.01 19.14-13.31 34.43-34.66 34.43m264.43 229.89h-64.18V296.32c0-26.14-9.34-44-32.56-44-17.74 0-28.24 12-32.91 23.69-1.75 4.2-2.22 9.92-2.22 15.76v113.66h-64.18V205.88h64.18v27.77c9.34-13.3 23.93-32.44 57.88-32.44 42.13 0 74 27.77 74 87.64Z'
};
const siMicrosoft: Brand = {
	title: 'Microsoft',
	hex: '00A4EF',
	box: 512,
	path: 'M31.87 30.58H244.7v212.81H31.87ZM266.89 30.58H479.7v212.81H266.89ZM31.87 265.61H244.7v212.8H31.87ZM266.89 265.61H479.7v212.8H266.89Z'
};
const siSlack: Brand = {
	title: 'Slack',
	hex: '4A154B',
	box: 512,
	path: 'M126.12 315.1A47.06 47.06 0 1 1 79.06 268h47.06ZM149.84 315.1a47.06 47.06 0 0 1 94.12 0v117.84a47.06 47.06 0 1 1-94.12 0ZM196.9 126.12A47.06 47.06 0 1 1 244 79.06v47.06ZM196.9 149.84a47.06 47.06 0 0 1 0 94.12H79.06a47.06 47.06 0 0 1 0-94.12ZM385.88 196.9a47.06 47.06 0 1 1 47.06 47.1h-47.06ZM362.16 196.9a47.06 47.06 0 0 1-94.12 0V79.06a47.06 47.06 0 1 1 94.12 0ZM315.1 385.88a47.06 47.06 0 1 1-47.1 47.06v-47.06ZM315.1 362.16a47.06 47.06 0 0 1 0-94.12h117.84a47.06 47.06 0 1 1 0 94.12Z'
};

// One entry per line, keyed by slug (the Go test reads these lines).
const brands: Record<string, Brand> = {
	airtable: siAirtable,
	amazon: siAmazon,
	ansible: siAnsible,
	asana: siAsana,
	brevo: siBrevo,
	calendly: siCalendly,
	clickup: siClickup,
	deepl: siDeepl,
	discord: siDiscord,
	docker: siDocker,
	dropbox: siDropbox,
	elevenlabs: siElevenlabs,
	facebook: siFacebook,
	git: siGit,
	gitea: siGitea,
	github: siGithub,
	gitlab: siGitlab,
	gmail: siGmail,
	googlecalendar: siGooglecalendar,
	google: siGoogle,
	googledocs: siGoogledocs,
	googledrive: siGoogledrive,
	googlesheets: siGooglesheets,
	googletasks: siGoogletasks,
	hubspot: siHubspot,
	instagram: siInstagram,
	jenkins: siJenkins,
	jira: siJira,
	linear: siLinear,
	linkedin: siLinkedIn,
	mailchimp: siMailchimp,
	mercadopago: siMercadopago,
	microsoft: siMicrosoft,
	mongodb: siMongodb,
	mysql: siMysql,
	notion: siNotion,
	openai: siOpenai,
	pagerduty: siPagerduty,
	postgresql: siPostgresql,
	redis: siRedis,
	sentry: siSentry,
	shopify: siShopify,
	slack: siSlack,
	stripe: siStripe,
	telegram: siTelegram,
	todoist: siTodoist,
	trello: siTrello,
	typeform: siTypeform,
	whatsapp: siWhatsapp,
	x: siX,
	youtube: siYoutube,
	zendesk: siZendesk
};

/** The slug of a step's logo: the one its setting picks (brandBy), else the type's. */
export function brandSlug(
	t: NodeType | undefined,
	n?: { params?: Record<string, unknown> }
): string | undefined {
	if (!t) return undefined;
	if (t.brandBy) {
		const p = t.brandBy.param;
		const v = n?.params?.[p] ?? t.params?.find((s) => s.name === p)?.default;
		const picked = typeof v === 'string' ? t.brandBy.values[v] : undefined;
		if (picked) return picked;
	}
	return t.brand || undefined;
}

/** The logo to draw for a step, or undefined to use its icon. */
export function brandFor(
	t: NodeType | undefined,
	n?: { params?: Record<string, unknown> }
): Brand | undefined {
	const slug = brandSlug(t, n);
	return slug ? brands[slug] : undefined;
}
