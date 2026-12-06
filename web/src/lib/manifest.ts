// Mirrors the Manifest schema in api/openapi.yaml. Replace with generated
// types once the web UI has more than a handful of endpoints.
export interface Manifest {
	name: string;
	public_url: string;
	server_version: string;
	api_versions: string[];
	server_key: string;
	registration: 'open' | 'invite' | 'approval' | 'oidc';
}

export async function fetchManifest(fetch: typeof globalThis.fetch): Promise<Manifest> {
	const res = await fetch('/.well-known/libretroopers.json');
	if (!res.ok) throw new Error(`manifest: HTTP ${res.status}`);
	return res.json();
}
