// Package war owns the galaxy and the tick. It is the only package that
// changes war state, and only through the tick or a logged GM action.
//
// The war advances on a fixed tick (GM-set, default 5 minutes). Each tick,
// in one database transaction: take accepted mission results queued since
// the last tick, update liberation (NextLiberation), resolve defense
// events, flip planets that reached 100%, run the enemy AI along supply
// lines, check major orders, write war_history, commit, and broadcast the
// changes over ws. The tick runs in a single goroutine, so war state never
// needs locking.
package war
