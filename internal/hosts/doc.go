// Package hosts manages the portless-managed block in /etc/hosts.
//
// It inserts and removes 127.0.0.1 entries between marker comments so that
// .localhost hostnames resolve without a custom DNS resolver. Operations are
// idempotent: syncing the same set of hostnames twice produces the same file.
package hosts
