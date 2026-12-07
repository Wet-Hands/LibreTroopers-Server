// The fonts a GM can choose in Settings. Generated from the @fontsource
// packages: only the Latin and Latin Extended files are bundled, and the
// browser downloads a font only when the galaxy uses it. Every font is
// under the SIL Open Font License.
//
// Keep the IDs in step with internal/settings/fonts.go.
import f0 from '@fontsource-variable/inter/files/inter-latin-wght-normal.woff2?url';
import f1 from '@fontsource-variable/inter/files/inter-latin-ext-wght-normal.woff2?url';
import f2 from '@fontsource/ibm-plex-sans/files/ibm-plex-sans-latin-400-normal.woff2?url';
import f3 from '@fontsource/ibm-plex-sans/files/ibm-plex-sans-latin-600-normal.woff2?url';
import f4 from '@fontsource/ibm-plex-sans/files/ibm-plex-sans-latin-ext-400-normal.woff2?url';
import f5 from '@fontsource/ibm-plex-sans/files/ibm-plex-sans-latin-ext-600-normal.woff2?url';
import f6 from '@fontsource-variable/space-grotesk/files/space-grotesk-latin-wght-normal.woff2?url';
import f7 from '@fontsource-variable/space-grotesk/files/space-grotesk-latin-ext-wght-normal.woff2?url';
import f8 from '@fontsource/titillium-web/files/titillium-web-latin-400-normal.woff2?url';
import f9 from '@fontsource/titillium-web/files/titillium-web-latin-600-normal.woff2?url';
import f10 from '@fontsource/titillium-web/files/titillium-web-latin-ext-400-normal.woff2?url';
import f11 from '@fontsource/titillium-web/files/titillium-web-latin-ext-600-normal.woff2?url';
import f12 from '@fontsource-variable/exo-2/files/exo-2-latin-wght-normal.woff2?url';
import f13 from '@fontsource-variable/exo-2/files/exo-2-latin-ext-wght-normal.woff2?url';
import f14 from '@fontsource/rajdhani/files/rajdhani-latin-400-normal.woff2?url';
import f15 from '@fontsource/rajdhani/files/rajdhani-latin-600-normal.woff2?url';
import f16 from '@fontsource/rajdhani/files/rajdhani-latin-ext-400-normal.woff2?url';
import f17 from '@fontsource/rajdhani/files/rajdhani-latin-ext-600-normal.woff2?url';
import f18 from '@fontsource-variable/orbitron/files/orbitron-latin-wght-normal.woff2?url';
import f19 from '@fontsource-variable/oxanium/files/oxanium-latin-wght-normal.woff2?url';
import f20 from '@fontsource-variable/oxanium/files/oxanium-latin-ext-wght-normal.woff2?url';
import f21 from '@fontsource/chakra-petch/files/chakra-petch-latin-400-normal.woff2?url';
import f22 from '@fontsource/chakra-petch/files/chakra-petch-latin-600-normal.woff2?url';
import f23 from '@fontsource/chakra-petch/files/chakra-petch-latin-ext-400-normal.woff2?url';
import f24 from '@fontsource/chakra-petch/files/chakra-petch-latin-ext-600-normal.woff2?url';
import f25 from '@fontsource-variable/source-serif-4/files/source-serif-4-latin-wght-normal.woff2?url';
import f26 from '@fontsource-variable/source-serif-4/files/source-serif-4-latin-ext-wght-normal.woff2?url';
import f27 from '@fontsource-variable/jetbrains-mono/files/jetbrains-mono-latin-wght-normal.woff2?url';
import f28 from '@fontsource-variable/jetbrains-mono/files/jetbrains-mono-latin-ext-wght-normal.woff2?url';
import f29 from '@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-400-normal.woff2?url';
import f30 from '@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-600-normal.woff2?url';
import f31 from '@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-ext-400-normal.woff2?url';
import f32 from '@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-ext-600-normal.woff2?url';
import f33 from '@fontsource/share-tech-mono/files/share-tech-mono-latin-400-normal.woff2?url';

export interface FontFace {
	url: string;
	weight: string;
	unicodeRange: string;
}

export interface FontChoice {
	id: string;
	label: string;
	group: 'System' | 'Sans' | 'Display' | 'Serif' | 'Monospace';
	/** The family name its faces register under; none for system fonts. */
	family?: string;
	/** The CSS font-family value. */
	stack: string;
	faces: FontFace[];
}

export const FONTS: FontChoice[] = [
	{ id: 'system', label: 'System (sans-serif)', group: 'System', stack: "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif", faces: [] },
	{ id: 'system-serif', label: 'System (serif)', group: 'System', stack: "ui-serif, Georgia, 'Times New Roman', serif", faces: [] },
	{ id: 'system-mono', label: 'System (monospace)', group: 'System', stack: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace', faces: [] },
	{
		id: 'inter',
		label: 'Inter',
		group: 'Sans',
		family: 'Inter',
		stack: "'Inter', sans-serif",
		faces: [
			{ url: f0, weight: '100 900', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f1, weight: '100 900', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'ibm-plex-sans',
		label: 'IBM Plex Sans',
		group: 'Sans',
		family: 'IBM Plex Sans',
		stack: "'IBM Plex Sans', sans-serif",
		faces: [
			{ url: f2, weight: '400', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f3, weight: '600', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f4, weight: '400', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' },
			{ url: f5, weight: '600', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'space-grotesk',
		label: 'Space Grotesk',
		group: 'Sans',
		family: 'Space Grotesk',
		stack: "'Space Grotesk', sans-serif",
		faces: [
			{ url: f6, weight: '300 700', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f7, weight: '300 700', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'titillium-web',
		label: 'Titillium Web',
		group: 'Sans',
		family: 'Titillium Web',
		stack: "'Titillium Web', sans-serif",
		faces: [
			{ url: f8, weight: '400', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f9, weight: '600', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f10, weight: '400', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' },
			{ url: f11, weight: '600', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'exo-2',
		label: 'Exo 2',
		group: 'Sans',
		family: 'Exo 2',
		stack: "'Exo 2', sans-serif",
		faces: [
			{ url: f12, weight: '100 900', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f13, weight: '100 900', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'rajdhani',
		label: 'Rajdhani',
		group: 'Sans',
		family: 'Rajdhani',
		stack: "'Rajdhani', sans-serif",
		faces: [
			{ url: f14, weight: '400', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f15, weight: '600', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f16, weight: '400', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' },
			{ url: f17, weight: '600', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'orbitron',
		label: 'Orbitron',
		group: 'Display',
		family: 'Orbitron',
		stack: "'Orbitron', sans-serif",
		faces: [
			{ url: f18, weight: '400 900', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' }
		]
	},
	{
		id: 'oxanium',
		label: 'Oxanium',
		group: 'Display',
		family: 'Oxanium',
		stack: "'Oxanium', sans-serif",
		faces: [
			{ url: f19, weight: '200 800', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f20, weight: '200 800', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'chakra-petch',
		label: 'Chakra Petch',
		group: 'Display',
		family: 'Chakra Petch',
		stack: "'Chakra Petch', sans-serif",
		faces: [
			{ url: f21, weight: '400', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f22, weight: '600', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f23, weight: '400', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' },
			{ url: f24, weight: '600', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'source-serif-4',
		label: 'Source Serif 4',
		group: 'Serif',
		family: 'Source Serif 4',
		stack: "'Source Serif 4', serif",
		faces: [
			{ url: f25, weight: '200 900', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f26, weight: '200 900', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C4,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'jetbrains-mono',
		label: 'JetBrains Mono',
		group: 'Monospace',
		family: 'JetBrains Mono',
		stack: "'JetBrains Mono', monospace",
		faces: [
			{ url: f27, weight: '100 800', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f28, weight: '100 800', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'ibm-plex-mono',
		label: 'IBM Plex Mono',
		group: 'Monospace',
		family: 'IBM Plex Mono',
		stack: "'IBM Plex Mono', monospace",
		faces: [
			{ url: f29, weight: '400', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f30, weight: '600', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' },
			{ url: f31, weight: '400', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C4,U+2113,U+2C60-2C7F,U+A720-A7FF' },
			{ url: f32, weight: '600', unicodeRange: 'U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C4,U+2113,U+2C60-2C7F,U+A720-A7FF' }
		]
	},
	{
		id: 'share-tech-mono',
		label: 'Share Tech Mono',
		group: 'Monospace',
		family: 'Share Tech Mono',
		stack: "'Share Tech Mono', monospace",
		faces: [
			{ url: f33, weight: '400', unicodeRange: 'U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD' }
		]
	},
];
