// Package cliutil provides helper functions for the portless CLI: port
// discovery, proxy health checks, state directory management, framework
// flag injection, and child process spawning with signal forwarding.
//
// Key functions:
//
//   - [FindFreePort] / [FindFreePortRange]: locate an unused TCP port
//   - [IsProxyRunning] / [WaitForProxy]: check if the proxy daemon is alive
//   - [ResolveStateDir] / [DiscoverState]: find the active state directory
//   - [InjectFrameworkFlags]: add --port/--host for Vite, Astro, etc.
//   - [SpawnCommand]: run a child process with signal forwarding and cleanup
package cliutil
