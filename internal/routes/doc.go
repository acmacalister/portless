// Package routes manages the persistent route table for portless.
//
// Routes are stored as a JSON array in a file (routes.json) inside the state
// directory. Concurrent access is serialized with a directory-based lock.
//
// Each [RouteMapping] maps a .localhost hostname to a local port and the PID
// of the process that registered it. Stale routes (whose process has exited)
// are automatically cleaned on load.
package routes
