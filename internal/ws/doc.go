// Package ws is the WebSocket hub at /api/v1/ws: one connection per
// client, JSON messages with a type field, subscriptions and fan-out.
// Every package that pushes live updates (war deltas, lobby state,
// signaling, tickets, report results) sends through it. The public web map
// connects without a token and only receives war.* messages.
package ws
