// Package missions issues signed mission tickets and validates result
// reports: ticket (signature, expiry, squad), quorum, agreement between
// reports, and the ruleset's sanity limits. Accepted results award XP and
// currency and are queued for the next war tick. Repeated disagreement
// flags a player for GM review rather than banning automatically.
package missions
