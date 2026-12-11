// Package forge holds the domain types every part of forge-scout shares: the
// keys of what it stores and serves. It declares no interfaces and does no
// IO; no forge library type appears in it, so a library's change stops at
// the adapter.
//
// Every enum is a string type whose value is its stored, wire and metric
// label spelling.
package forge
