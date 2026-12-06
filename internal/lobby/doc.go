// Package lobby keeps lobbies in memory, runs quickplay matchmaking and
// relays WebRTC signaling (SDP and ICE, opaque to the server) between
// lobby members over ws. Players on probation can join but not host.
// Empty lobbies, and lobbies stuck connecting for 2 minutes, are removed.
package lobby
