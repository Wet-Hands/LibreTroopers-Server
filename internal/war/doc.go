// Package war owns the galaxy and its turns. It is the only package that
// changes war state, and only through a turn or a logged GM action.
//
// A galaxy is prepared until a GM starts the war. Then a turn runs every
// tick_minutes (GM-set, default 5). Each turn, in one database
// transaction: take the contributions queued since the last turn (from
// accepted missions, or the simulator), update liberation
// (NextLiberation) on the planets players can attack (Rules.AttackScope),
// give planets that reached 100% to the players, settle attacks, start
// the enemies' own attacks (EnemyRules), check the end conditions
// (EndRules), write war_history and war_events, and commit. Turns and GM
// actions are serialized by turnMu; missed turns are skipped, not caught
// up.
package war
