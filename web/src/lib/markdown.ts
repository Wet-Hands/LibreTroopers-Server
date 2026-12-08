import MarkdownIt from 'markdown-it';

// Raw HTML in a post shows as text, so a post can't run scripts or break
// the page. markdown-it also refuses javascript: and similar links.
const md = new MarkdownIt({ html: false, linkify: true, breaks: true });

// Links to other sites can't reach back into this page.
const defaultLinkOpen = md.renderer.rules.link_open ?? ((tokens, i, options, _env, self) => self.renderToken(tokens, i, options));
md.renderer.rules.link_open = (tokens, i, options, env, self) => {
	const href = String(tokens[i].attrGet('href') ?? '');
	if (/^[a-z][a-z0-9+.-]*:/i.test(href)) tokens[i].attrSet('rel', 'noopener noreferrer nofollow');
	return defaultLinkOpen(tokens, i, options, env, self);
};

/** A post's Markdown as HTML, safe to put in the page. */
export function renderMarkdown(text: string): string {
	return md.render(text);
}

/** The start of a post as plain text, for previews. */
export function excerpt(text: string, max = 180): string {
	const doc = new DOMParser().parseFromString(md.render(text), 'text/html');
	const plain = (doc.body.textContent ?? '').replace(/\s+/g, ' ').trim();
	if (plain.length <= max) return plain;
	const cut = plain.slice(0, max);
	const space = cut.lastIndexOf(' ');
	return (space > max * 0.6 ? cut.slice(0, space) : cut).replace(/[\s.,;:!?-]+$/, '') + '…';
}
