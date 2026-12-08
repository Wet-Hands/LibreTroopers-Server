import type { Post } from './types.ts';

/** Whether a GM changed the post after it was published. */
export function edited(p: Post): boolean {
	return new Date(p.updated_at).getTime() - new Date(p.published_at).getTime() > 60_000;
}
