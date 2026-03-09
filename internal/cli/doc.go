// Package cli implements the portless command-line interface.
//
// It parses arguments and dispatches to sub-commands: proxy start/stop,
// run (auto-named), named mode, alias, list, get, trust, and hosts sync/clean.
//
// The [Run] function is the entry point called from main.
package cli
