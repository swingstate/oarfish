// Package applist reads the app list (ADR 0023 A): the data of the apps that
// Oarfish can set up. The list is data only; it has no member for a command, an
// engine option, a host path, a device or a right, so it cannot widen what an
// app may do. Parsing is strict. The package uses the standard library only, so
// that the root side can read it.
package applist
