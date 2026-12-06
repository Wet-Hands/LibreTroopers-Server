// Package moderation owns local bans, the signed ban list this server can
// publish at /api/v1/banlist.json, subscriptions to other servers' lists
// (fetched hourly, signature checked against a pinned key, applied by a
// per-subscription policy: block, probation or flag), and the audit log.
package moderation
