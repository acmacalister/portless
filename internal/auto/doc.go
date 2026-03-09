// Package auto provides automatic project name inference and hostname
// sanitization for portless.
//
// It discovers a project name by inspecting package.json, the git repository
// root, and the working directory. Names are sanitized into valid DNS labels
// suitable for use as .localhost subdomains.
//
// When working inside a git worktree on a non-default branch, a prefix derived
// from the branch name is prepended to the hostname (e.g.
// "feature-x.myapp.localhost").
package auto
