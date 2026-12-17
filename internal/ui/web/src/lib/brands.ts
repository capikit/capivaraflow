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

/** A logo: its name and its path on a 24 by 24 box. */
export interface Brand {
	title: string;
	path: string;
	/** how the path fills its holes ('evenodd' for logos drawn that way) */
	rule?: 'evenodd' | 'nonzero';
}

// simple-icons has no OpenAI logo; the AI providers' set has one.
const siOpenai: Brand = {
	title: 'OpenAI',
	path: aiBrands.openai.paths[0].d,
	rule: aiBrands.openai.paths[0].rule
};

// One entry per line, keyed by slug (the Go test reads these lines).
const brands: Record<string, Brand> = {
	airtable: siAirtable,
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
	mailchimp: siMailchimp,
	mercadopago: siMercadopago,
	mongodb: siMongodb,
	mysql: siMysql,
	notion: siNotion,
	openai: siOpenai,
	pagerduty: siPagerduty,
	postgresql: siPostgresql,
	redis: siRedis,
	sentry: siSentry,
	shopify: siShopify,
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
