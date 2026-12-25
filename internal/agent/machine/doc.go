// Package machine implements the local and remote/sandbox execution machine
// registry and the bidirectional MachineBus WebSocket protocol.
//
// Invariants:
//   - "local" is always registered on Open and returned first by List and ProtocolMachines.
//   - Remote machine IDs pass ValidRemoteID and exclude path separators or spaces.
//
// Concurrency & lifecycle:
//   - Service guards the remotes map with remotesMu and assigns monotonically
//     increasing connection IDs via atomic.Uint64.
//   - Background wake-probe and WebSocket loops run on Host.Tasks() and stop on Close.
package machine
