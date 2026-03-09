package cli

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/acmacalister/portless/internal/auto"
	"github.com/acmacalister/portless/internal/certs"
	"github.com/acmacalister/portless/internal/cliutil"
	"github.com/acmacalister/portless/internal/hosts"
	"github.com/acmacalister/portless/internal/proxy"
	"github.com/acmacalister/portless/internal/routes"
	"github.com/acmacalister/portless/internal/types"
	"github.com/acmacalister/portless/internal/utils"
)

// Version is the build version injected by goreleaser via ldflags.
var Version = "dev"

const (
	debounceMs       = 100
	exitTimeoutMs    = 2000
	sudoSpawnTimeout = 30
)

func bold(s string) string   { return "\033[1m" + s + "\033[0m" }
func green(s string) string  { return "\033[32m" + s + "\033[0m" }
func red(s string) string    { return "\033[31m" + s + "\033[0m" }
func yellow(s string) string { return "\033[33m" + s + "\033[0m" }
func blue(s string) string   { return "\033[34m" + s + "\033[0m" }
func cyan(s string) string   { return "\033[36m" + s + "\033[0m" }
func gray(s string) string   { return "\033[90m" + s + "\033[0m" }

// Run is the CLI entry point. It parses os.Args and dispatches to the
// appropriate sub-command (proxy, run, alias, list, etc.).
func Run() {
	args := os.Args[1:]

	if os.Getenv("PORTLESS") == "0" || os.Getenv("PORTLESS") == "skip" {
		if len(args) >= 2 && args[0] != "proxy" {
			var commandArgs []string
			if args[0] == "run" {
				parsed := parseRunArgs(args[1:])
				commandArgs = parsed.commandArgs
			} else {
				parsed := parseAppArgs(args)
				commandArgs = parsed.commandArgs
			}
			if len(commandArgs) == 0 {
				fmt.Fprintln(os.Stderr, red("Error: No command provided."))
				os.Exit(1)
			}
			cliutil.SpawnCommand(commandArgs, nil, nil)
			return
		}
	}

	if args[0] == "--name" && len(args) > 1 {
		args = args[1:]
		if os.Getenv("PORTLESS") == "0" || os.Getenv("PORTLESS") == "skip" {
			parsed := parseAppArgs(args)
			if len(parsed.commandArgs) == 0 {
				fmt.Fprintln(os.Stderr, red("Error: No command provided."))
				os.Exit(1)
			}
			cliutil.SpawnCommand(parsed.commandArgs, nil, nil)
			return
		}
		handleNamedMode(args)
		return
	}

	isRunCommand := false
	if len(args) > 0 && args[0] == "run" {
		isRunCommand = true
		args = args[1:]
	}

	if !isRunCommand {
		if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
			printHelp()
			return
		}
		if args[0] == "--version" || args[0] == "-v" {
			fmt.Println(Version)
			return
		}

		switch args[0] {
		case "trust":
			handleTrust()
			return
		case "list":
			handleList()
			return
		case "get":
			handleGet(args)
			return
		case "alias":
			handleAlias(args)
			return
		case "hosts":
			handleHosts(args)
			return
		case "proxy":
			handleProxy(args)
			return
		}
	}

	if isRunCommand {
		handleRunMode(args)
	} else {
		handleNamedMode(args)
	}
}

func startProxyServer(store *routes.RouteStore, proxyPort int, tlsOptions *types.TLSConfig) {
	store.EnsureDir()

	routesPath := store.GetRoutesPath()
	if _, err := os.Stat(routesPath); os.IsNotExist(err) {
		_ = os.WriteFile(routesPath, []byte("[]"), routes.FileMode)
	}
	_ = os.Chmod(routesPath, routes.FileMode)
	utils.FixOwnership(routesPath)

	cachedRoutes := store.LoadRoutes(false)
	autoSyncHosts := os.Getenv("PORTLESS_SYNC_HOSTS") == "1"

	if autoSyncHosts {
		hostnames := make([]string, len(cachedRoutes))
		for i, r := range cachedRoutes {
			hostnames[i] = r.Hostname
		}
		hosts.SyncHostsFile(hostnames)
	}

	isTLS := tlsOptions != nil

	ps, err := proxy.CreateProxyServer(types.ProxyServerOptions{
		GetRoutes: func() []types.RouteInfo {
			result := make([]types.RouteInfo, len(cachedRoutes))
			for i, r := range cachedRoutes {
				result[i] = types.RouteInfo{Hostname: r.Hostname, Port: r.Port}
			}
			return result
		},
		ProxyPort: proxyPort,
		OnError:   func(msg string) { fmt.Fprintln(os.Stderr, red(msg)) },
		TLS:       tlsOptions,
	})
	if err != nil {
		if strings.Contains(err.Error(), "address already in use") {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Port %d is already in use.", proxyPort)))
			fmt.Fprintln(os.Stderr, blue("Stop the existing proxy first:"))
			fmt.Fprintln(os.Stderr, cyan("  portless proxy stop"))
		} else if strings.Contains(err.Error(), "permission denied") {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Permission denied for port %d.", proxyPort)))
			fmt.Fprintln(os.Stderr, blue("Either run with sudo:"))
			fmt.Fprintln(os.Stderr, cyan("  sudo portless proxy start -p 80"))
		} else {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Proxy error: %s", err)))
		}
		os.Exit(1)
	}

	_ = os.WriteFile(store.PidPath, []byte(strconv.Itoa(os.Getpid())), routes.FileMode)
	_ = os.WriteFile(store.PortFilePath, []byte(strconv.Itoa(proxyPort)), routes.FileMode)
	cliutil.WriteTlsMarker(store.Dir, isTLS)
	utils.FixOwnership(store.Dir, store.PidPath, store.PortFilePath)

	proto := "HTTP"
	if isTLS {
		proto = "HTTPS/2"
	}
	fmt.Println(green(fmt.Sprintf("%s proxy listening on port %d", proto, proxyPort)))
	fmt.Println(cyan("\nProxy is running. Press Ctrl+C to stop.\n"))
	fmt.Println(gray(fmt.Sprintf("Routes file: %s", store.GetRoutesPath())))

	go func() {
		ticker := time.NewTicker(time.Duration(debounceMs*30) * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			newRoutes := store.LoadRoutes(false)
			if !routesEqual(cachedRoutes, newRoutes) {
				cachedRoutes = newRoutes
				if autoSyncHosts {
					hostnames := make([]string, len(cachedRoutes))
					for i, r := range cachedRoutes {
						hostnames[i] = r.Hostname
					}
					hosts.SyncHostsFile(hostnames)
				}
			}
		}
	}()

	_ = ps.Serve()
}

func routesEqual(a, b []routes.RouteMapping) bool {
	if len(a) != len(b) {
		return false
	}
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	return string(aj) == string(bj)
}

func stopProxy(store *routes.RouteStore, proxyPort int, tlsMode bool) {
	pidPath := store.PidPath

	if _, err := os.Stat(pidPath); os.IsNotExist(err) {
		if cliutil.IsProxyRunning(proxyPort, tlsMode) {
			fmt.Println(yellow(fmt.Sprintf("PID file is missing but port %d is still in use.", proxyPort)))
			pid := cliutil.FindPidOnPort(proxyPort)
			if pid > 0 {
				if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
					fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Failed to stop proxy: %s", err)))
				} else {
					_ = os.Remove(store.PortFilePath)
					fmt.Println(green(fmt.Sprintf("Killed process %d. Proxy stopped.", pid)))
				}
			} else if os.Getuid() != 0 {
				fmt.Fprintln(os.Stderr, red("Cannot identify the process. It may be running as root."))
				fmt.Fprintln(os.Stderr, blue("Try stopping with sudo:"))
				fmt.Fprintln(os.Stderr, cyan("  sudo portless proxy stop"))
			} else {
				fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Could not identify the process on port %d.", proxyPort)))
			}
		} else {
			fmt.Println(yellow("Proxy is not running."))
		}
		return
	}

	data, err := os.ReadFile(pidPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, red("Failed to read PID file."))
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		fmt.Fprintln(os.Stderr, red("Corrupted PID file. Removing it."))
		_ = os.Remove(pidPath)
		return
	}

	if err := syscall.Kill(pid, 0); err != nil {
		fmt.Println(yellow("Proxy process is no longer running. Cleaning up stale files."))
		_ = os.Remove(pidPath)
		_ = os.Remove(store.PortFilePath)
		return
	}

	if !cliutil.IsProxyRunning(proxyPort, tlsMode) {
		fmt.Println(yellow(fmt.Sprintf("PID file exists but port %d is not listening. The PID may have been recycled.", proxyPort)))
		fmt.Println(yellow("Removing stale PID file."))
		_ = os.Remove(pidPath)
		return
	}

	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Failed to stop proxy: %s", err)))
		return
	}
	_ = os.Remove(pidPath)
	_ = os.Remove(store.PortFilePath)
	fmt.Println(green("Proxy stopped."))
}

func listRoutes(store *routes.RouteStore, proxyPort int, tlsMode bool) {
	routeList := store.LoadRoutes(false)

	if len(routeList) == 0 {
		fmt.Println(yellow("No active routes."))
		fmt.Println(gray("Start an app with: portless <name> <command>"))
		return
	}

	fmt.Println(blue(bold("\nActive routes:\n")))
	for _, r := range routeList {
		url := utils.FormatURL(r.Hostname, proxyPort, tlsMode)
		label := fmt.Sprintf("(pid %d)", r.Pid)
		if r.Pid == 0 {
			label = "(alias)"
		}
		fmt.Printf("  %s  %s  %s  %s\n", cyan(url), gray("->"), fmt.Sprintf("localhost:%d", r.Port), gray(label))
	}
	fmt.Println()
}

func runApp(store *routes.RouteStore, proxyPort int, stateDir, name string, commandArgs []string,
	tlsMode, force bool, autoInfo *autoInfoData, desiredPort int) {
	hostname, err := utils.ParseHostname(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
		os.Exit(1)
	}

	fmt.Println(blue(bold("\nportless\n")))
	fmt.Println(gray(fmt.Sprintf("-- %s (auto-resolves to 127.0.0.1)", hostname)))
	if autoInfo != nil {
		baseName := name
		if autoInfo.prefix != "" {
			baseName = name[len(autoInfo.prefix)+1:]
		}
		fmt.Println(gray(fmt.Sprintf("-- Name %q (from %s)", baseName, autoInfo.nameSource)))
		if autoInfo.prefix != "" {
			fmt.Println(gray(fmt.Sprintf("-- Prefix %q (from %s)", autoInfo.prefix, autoInfo.prefixSource)))
		}
	}

	if !cliutil.IsProxyRunning(proxyPort, tlsMode) {
		defaultPort := cliutil.GetDefaultPort()
		needsSudo := defaultPort < cliutil.PrivilegedPortThreshold
		wantHttps := cliutil.IsHttpsEnvEnabled()

		if needsSudo {
			answer := cliutil.Prompt(yellow("Proxy not running. Start it? [Y/n/skip] "))
			if answer == "n" || answer == "no" {
				fmt.Println(gray("Cancelled."))
				os.Exit(0)
			}
			if answer == "s" || answer == "skip" {
				fmt.Println(gray("Skipping proxy, running command directly...\n"))
				cliutil.SpawnCommand(commandArgs, nil, nil)
				return
			}

			fmt.Println(yellow("Starting proxy (requires sudo)..."))
			startArgs := []string{os.Args[0], "proxy", "start"}
			if wantHttps {
				startArgs = append(startArgs, "--https")
			}
			cmd := exec.Command("sudo", startArgs...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				fmt.Fprintln(os.Stderr, red("Failed to start proxy."))
				os.Exit(1)
			}
		} else {
			fmt.Println(yellow("Starting proxy..."))
			startArgs := []string{"proxy", "start"}
			if wantHttps {
				startArgs = append(startArgs, "--https")
			}
			cmd := exec.Command(os.Args[0], startArgs...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				fmt.Fprintln(os.Stderr, red("Failed to start proxy."))
				os.Exit(1)
			}
		}

		autoTls := cliutil.ReadTlsMarker(stateDir)
		if !cliutil.WaitForProxy(defaultPort, autoTls) {
			fmt.Fprintln(os.Stderr, red("Proxy failed to start (timed out waiting for it to listen)."))
			os.Exit(1)
		}
		tlsMode = autoTls
		fmt.Println(green("Proxy started in background"))
	} else {
		fmt.Println(gray("-- Proxy is running"))
	}

	port := desiredPort
	if port == 0 {
		var err error
		port, err = cliutil.FindFreePort()
		if err != nil {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
			os.Exit(1)
		}
	}
	if desiredPort > 0 {
		fmt.Println(green(fmt.Sprintf("-- Using port %d (fixed)", port)))
	} else {
		fmt.Println(green(fmt.Sprintf("-- Using port %d", port)))
	}

	if err := store.AddRoute(hostname, port, os.Getpid(), force); err != nil {
		if _, ok := err.(*routes.RouteConflictError); ok {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
		os.Exit(1)
	}

	finalURL := utils.FormatURL(hostname, proxyPort, tlsMode)
	fmt.Println(cyan(bold(fmt.Sprintf("\n  -> %s\n", finalURL))))

	commandArgs = cliutil.InjectFrameworkFlags(commandArgs, port)

	fmt.Println(gray(fmt.Sprintf("Running: PORT=%d HOST=127.0.0.1 PORTLESS_URL=%s %s\n",
		port, finalURL, strings.Join(commandArgs, " "))))

	env := map[string]string{}
	for _, e := range os.Environ() {
		if idx := strings.IndexByte(e, '='); idx >= 0 {
			env[e[:idx]] = e[idx+1:]
		}
	}
	env["PORT"] = strconv.Itoa(port)
	env["HOST"] = "127.0.0.1"
	env["PORTLESS_URL"] = finalURL
	env["__VITE_ADDITIONAL_SERVER_ALLOWED_HOSTS"] = ".localhost"

	cliutil.SpawnCommand(commandArgs, env, func() {
		_ = store.RemoveRoute(hostname)
	})
}

type autoInfoData struct {
	nameSource   string
	prefix       string
	prefixSource string
}

type parsedRunArgs struct {
	force       bool
	appPort     int
	commandArgs []string
}

type parsedAppArgs struct {
	force       bool
	appPort     int
	name        string
	commandArgs []string
}

func parseRunArgs(args []string) parsedRunArgs {
	result := parsedRunArgs{}
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		switch args[i] {
		case "--":
			i++
			goto done
		case "--force":
			result.force = true
		case "--app-port":
			i++
			if i < len(args) {
				p, err := strconv.Atoi(args[i])
				if err == nil && p >= 1 && p <= 65535 {
					result.appPort = p
				} else {
					fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Invalid app port %q", args[i])))
					os.Exit(1)
				}
			}
		case "--help", "-h":
			printRunHelp()
			os.Exit(0)
		default:
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Unknown flag %q.", args[i])))
			os.Exit(1)
		}
		i++
	}
done:
	if result.appPort == 0 {
		if p, ok := cliutil.AppPortFromEnv(); ok {
			result.appPort = p
		}
	}
	result.commandArgs = args[i:]
	return result
}

func parseAppArgs(args []string) parsedAppArgs {
	result := parsedAppArgs{}
	i := 0

	for i < len(args) && strings.HasPrefix(args[i], "-") {
		switch args[i] {
		case "--":
			i++
			goto getName
		case "--force":
			result.force = true
		case "--app-port":
			i++
			if i < len(args) {
				p, err := strconv.Atoi(args[i])
				if err == nil && p >= 1 && p <= 65535 {
					result.appPort = p
				}
			}
		default:
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Unknown flag %q.", args[i])))
			os.Exit(1)
		}
		i++
	}

getName:
	if i < len(args) {
		result.name = args[i]
		i++
	}

	for i < len(args) && strings.HasPrefix(args[i], "--") {
		switch args[i] {
		case "--":
			i++
			goto done2
		case "--force":
			result.force = true
		case "--app-port":
			i++
			if i < len(args) {
				p, err := strconv.Atoi(args[i])
				if err == nil && p >= 1 && p <= 65535 {
					result.appPort = p
				}
			}
		default:
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Unknown flag %q.", args[i])))
			os.Exit(1)
		}
		i++
	}

done2:
	if result.appPort == 0 {
		if p, ok := cliutil.AppPortFromEnv(); ok {
			result.appPort = p
		}
	}
	result.commandArgs = args[i:]
	return result
}

func handleTrust() {
	state := cliutil.DiscoverState()
	trusted, errMsg := certs.TrustCA(state.Dir)
	if trusted {
		fmt.Println(green("Local CA added to system trust store."))
		fmt.Println(gray("Browsers will now trust portless HTTPS certificates."))
	} else {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Failed to trust CA: %s", errMsg)))
		os.Exit(1)
	}
}

func handleList() {
	state := cliutil.DiscoverState()
	store := routes.NewRouteStore(state.Dir, &routes.RouteStoreOptions{
		OnWarning: func(msg string) { fmt.Fprintln(os.Stderr, yellow(msg)) },
	})
	listRoutes(store, state.Port, state.TLS)
}

func handleGet(args []string) {
	if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Println(bold("portless get") + " - Print the URL for a service.")
		fmt.Println("\nUsage: " + cyan("portless get <name>"))
		os.Exit(0)
	}

	skipWorktree := false
	var positional []string
	for i := 1; i < len(args); i++ {
		if args[i] == "--no-worktree" {
			skipWorktree = true
		} else if strings.HasPrefix(args[i], "-") {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Unknown flag %q.", args[i])))
			os.Exit(1)
		} else {
			positional = append(positional, args[i])
		}
	}

	if len(positional) == 0 {
		fmt.Fprintln(os.Stderr, red("Error: Missing service name."))
		fmt.Fprintln(os.Stderr, cyan("  portless get <name>"))
		os.Exit(1)
	}

	name := positional[0]
	effectiveName := name
	if !skipWorktree {
		if wt := auto.DetectWorktreePrefix(""); wt != nil {
			effectiveName = wt.Prefix + "." + name
		}
	}
	hostname, err := utils.ParseHostname(effectiveName)
	if err != nil {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
		os.Exit(1)
	}

	state := cliutil.DiscoverState()
	url := utils.FormatURL(hostname, state.Port, state.TLS)
	fmt.Print(url + "\n")
}

func handleAlias(args []string) {
	if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Println(bold("portless alias") + " - Register a static route.")
		fmt.Println("\nUsage:")
		fmt.Println(cyan("  portless alias <name> <port>"))
		fmt.Println(cyan("  portless alias --remove <name>"))
		os.Exit(0)
	}

	state := cliutil.DiscoverState()
	store := routes.NewRouteStore(state.Dir, &routes.RouteStoreOptions{
		OnWarning: func(msg string) { fmt.Fprintln(os.Stderr, yellow(msg)) },
	})

	if len(args) > 1 && args[1] == "--remove" {
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, red("Error: No alias name provided."))
			os.Exit(1)
		}
		hostname, err := utils.ParseHostname(args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
			os.Exit(1)
		}
		routeList := store.LoadRoutes(false)
		found := false
		for _, r := range routeList {
			if r.Hostname == hostname && r.Pid == 0 {
				found = true
				break
			}
		}
		if !found {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: No alias found for %q.", hostname)))
			os.Exit(1)
		}
		_ = store.RemoveRoute(hostname)
		fmt.Println(green(fmt.Sprintf("Removed alias: %s", hostname)))
		return
	}

	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, red("Error: Missing arguments."))
		fmt.Fprintln(os.Stderr, cyan("  portless alias <name> <port>"))
		os.Exit(1)
	}

	hostname, err := utils.ParseHostname(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
		os.Exit(1)
	}
	port, err := strconv.Atoi(args[2])
	if err != nil || port < 1 || port > 65535 {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Invalid port %q.", args[2])))
		os.Exit(1)
	}

	force := false
	for _, a := range args[3:] {
		if a == "--force" {
			force = true
		}
	}
	_ = store.AddRoute(hostname, port, 0, force)
	fmt.Println(green(fmt.Sprintf("Alias registered: %s -> localhost:%d", hostname, port)))
}

func handleHosts(args []string) {
	if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Println(bold("portless hosts") + " - Manage /etc/hosts entries.")
		fmt.Println("\nUsage:")
		fmt.Println(cyan("  sudo portless hosts sync"))
		fmt.Println(cyan("  sudo portless hosts clean"))
		os.Exit(0)
	}

	if len(args) > 1 && args[1] == "clean" {
		if hosts.CleanHostsFile() {
			fmt.Println(green("Removed portless entries from /etc/hosts."))
		} else {
			fmt.Fprintln(os.Stderr, red("Failed to update /etc/hosts (requires sudo)."))
			os.Exit(1)
		}
		return
	}

	if len(args) < 2 || args[1] != "sync" {
		fmt.Println("Usage:")
		fmt.Println(cyan("  sudo portless hosts sync"))
		fmt.Println(cyan("  sudo portless hosts clean"))
		if len(args) >= 2 && args[1] != "sync" {
			os.Exit(1)
		}
		return
	}

	state := cliutil.DiscoverState()
	store := routes.NewRouteStore(state.Dir, &routes.RouteStoreOptions{
		OnWarning: func(msg string) { fmt.Fprintln(os.Stderr, yellow(msg)) },
	})

	routeList := store.LoadRoutes(false)
	if len(routeList) == 0 {
		fmt.Println(yellow("No active routes to sync."))
		return
	}
	hostnames := make([]string, len(routeList))
	for i, r := range routeList {
		hostnames[i] = r.Hostname
	}
	if hosts.SyncHostsFile(hostnames) {
		fmt.Println(green(fmt.Sprintf("Synced %d hostname(s) to /etc/hosts:", len(hostnames))))
		for _, h := range hostnames {
			fmt.Println(cyan(fmt.Sprintf("  127.0.0.1 %s", h)))
		}
	} else {
		fmt.Fprintln(os.Stderr, red("Failed to update /etc/hosts (requires sudo)."))
		os.Exit(1)
	}
}

func handleProxy(args []string) {
	if len(args) > 1 && args[1] == "stop" {
		state := cliutil.DiscoverState()
		store := routes.NewRouteStore(state.Dir, &routes.RouteStoreOptions{
			OnWarning: func(msg string) { fmt.Fprintln(os.Stderr, yellow(msg)) },
		})
		stopProxy(store, state.Port, state.TLS)
		return
	}

	if len(args) < 2 || args[1] != "start" {
		fmt.Println(bold("portless proxy") + " - Manage the proxy server.")
		fmt.Println("\nUsage:")
		fmt.Println(cyan("  portless proxy start"))
		fmt.Println(cyan("  portless proxy start --https"))
		fmt.Println(cyan("  portless proxy start --foreground"))
		fmt.Println(cyan("  portless proxy stop"))
		if len(args) >= 2 && args[1] != "start" && args[1] != "--help" && args[1] != "-h" {
			os.Exit(1)
		}
		return
	}

	isForeground := containsFlag(args, "--foreground")

	proxyPort := cliutil.GetDefaultPort()
	if idx := findFlagIndex(args, "--port", "-p"); idx >= 0 && idx+1 < len(args) {
		p, err := strconv.Atoi(args[idx+1])
		if err != nil || p < 1 || p > 65535 {
			fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Invalid port number: %s", args[idx+1])))
			os.Exit(1)
		}
		proxyPort = p
	}

	hasNoTls := containsFlag(args, "--no-tls")
	hasHttpsFlag := containsFlag(args, "--https")
	wantHttps := !hasNoTls && (hasHttpsFlag || cliutil.IsHttpsEnvEnabled())

	var customCertPath, customKeyPath string
	if idx := findFlagIndex(args, "--cert"); idx >= 0 && idx+1 < len(args) {
		customCertPath = args[idx+1]
	}
	if idx := findFlagIndex(args, "--key"); idx >= 0 && idx+1 < len(args) {
		customKeyPath = args[idx+1]
	}
	if (customCertPath != "") != (customKeyPath != "") {
		fmt.Fprintln(os.Stderr, red("Error: --cert and --key must be used together."))
		os.Exit(1)
	}

	useHttps := wantHttps || (customCertPath != "" && customKeyPath != "")

	stateDir := cliutil.ResolveStateDir(proxyPort)
	store := routes.NewRouteStore(stateDir, &routes.RouteStoreOptions{
		OnWarning: func(msg string) { fmt.Fprintln(os.Stderr, yellow(msg)) },
	})

	if cliutil.IsProxyRunning(proxyPort, false) {
		if !isForeground {
			fmt.Println(yellow(fmt.Sprintf("Proxy is already running on port %d.", proxyPort)))
		}
		return
	}

	if proxyPort < cliutil.PrivilegedPortThreshold && os.Getuid() != 0 {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: Port %d requires sudo.", proxyPort)))
		os.Exit(1)
	}

	var tlsOptions *types.TLSConfig
	if useHttps {
		store.EnsureDir()
		if customCertPath != "" && customKeyPath != "" {
			certData, err := os.ReadFile(customCertPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error reading cert: %s", err)))
				os.Exit(1)
			}
			keyData, err := os.ReadFile(customKeyPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error reading key: %s", err)))
				os.Exit(1)
			}
			tlsOptions = &types.TLSConfig{Cert: certData, Key: keyData}
		} else {
			fmt.Println(gray("Ensuring TLS certificates..."))
			certPath, keyPath, _, caGenerated, err := certs.EnsureCerts(stateDir)
			if err != nil {
				fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
				os.Exit(1)
			}
			if caGenerated {
				fmt.Println(green("Generated local CA certificate."))
			}

			if !certs.IsCATrusted(stateDir) {
				fmt.Println(yellow("Adding CA to system trust store..."))
				trusted, errMsg := certs.TrustCA(stateDir)
				if trusted {
					fmt.Println(green("CA added to system trust store."))
				} else {
					fmt.Println(yellow(fmt.Sprintf("Could not add CA to system trust store: %s", errMsg)))
					fmt.Println(yellow("Run: portless trust"))
				}
			}

			certData, _ := os.ReadFile(certPath)
			keyData, _ := os.ReadFile(keyPath)
			sniCallback := certs.CreateSNICallback(stateDir, certData, keyData)
			tlsOptions = &types.TLSConfig{
				Cert:           certData,
				Key:            keyData,
				GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) { return sniCallback(hello) },
			}
		}
	}

	if isForeground {
		fmt.Println(blue(bold("\nportless proxy\n")))
		startProxyServer(store, proxyPort, tlsOptions)
		return
	}

	store.EnsureDir()
	logPath := filepath.Join(stateDir, "proxy.log")
	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
		os.Exit(1)
	}
	utils.FixOwnership(logPath)

	daemonArgs := []string{os.Args[0], "proxy", "start", "--foreground"}
	if proxyPort != cliutil.DefaultProxyPort {
		daemonArgs = append(daemonArgs, "--port", strconv.Itoa(proxyPort))
	}
	if useHttps {
		if customCertPath != "" && customKeyPath != "" {
			daemonArgs = append(daemonArgs, "--cert", customCertPath, "--key", customKeyPath)
		} else {
			daemonArgs = append(daemonArgs, "--https")
		}
	}

	cmd := exec.Command(daemonArgs[0], daemonArgs[1:]...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = os.Environ()

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Failed to start proxy: %s", err)))
		os.Exit(1)
	}
	_ = cmd.Process.Release()
	_ = logFile.Close()

	if !cliutil.WaitForProxy(proxyPort, useHttps) {
		fmt.Fprintln(os.Stderr, red("Proxy failed to start (timed out)."))
		fmt.Fprintln(os.Stderr, gray(fmt.Sprintf("Logs: %s", logPath)))
		os.Exit(1)
	}

	proto := "HTTP"
	if useHttps {
		proto = "HTTPS/2"
	}
	fmt.Println(green(fmt.Sprintf("%s proxy started on port %d", proto, proxyPort)))
}

func handleRunMode(args []string) {
	parsed := parseRunArgs(args)

	if len(parsed.commandArgs) == 0 {
		fmt.Fprintln(os.Stderr, red("Error: No command provided."))
		fmt.Fprintln(os.Stderr, cyan("  portless run <command...>"))
		os.Exit(1)
	}

	inferred, err := auto.InferProjectName("")
	if err != nil {
		fmt.Fprintln(os.Stderr, red(fmt.Sprintf("Error: %s", err)))
		os.Exit(1)
	}
	worktree := auto.DetectWorktreePrefix("")
	effectiveName := inferred.Name
	if worktree != nil {
		effectiveName = worktree.Prefix + "." + inferred.Name
	}

	state := cliutil.DiscoverState()
	store := routes.NewRouteStore(state.Dir, &routes.RouteStoreOptions{
		OnWarning: func(msg string) { fmt.Fprintln(os.Stderr, yellow(msg)) },
	})

	ai := &autoInfoData{nameSource: inferred.Source}
	if worktree != nil {
		ai.prefix = worktree.Prefix
		ai.prefixSource = worktree.Source
	}

	runApp(store, state.Port, state.Dir, effectiveName, parsed.commandArgs, state.TLS, parsed.force, ai, parsed.appPort)
}

func handleNamedMode(args []string) {
	parsed := parseAppArgs(args)

	if len(parsed.commandArgs) == 0 {
		fmt.Fprintln(os.Stderr, red("Error: No command provided."))
		fmt.Fprintln(os.Stderr, cyan("  portless <name> <command...>"))
		os.Exit(1)
	}

	state := cliutil.DiscoverState()
	store := routes.NewRouteStore(state.Dir, &routes.RouteStoreOptions{
		OnWarning: func(msg string) { fmt.Fprintln(os.Stderr, yellow(msg)) },
	})
	runApp(store, state.Port, state.Dir, parsed.name, parsed.commandArgs, state.TLS, parsed.force, nil, parsed.appPort)
}

func containsFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func findFlagIndex(args []string, flags ...string) int {
	for i, a := range args {
		for _, f := range flags {
			if a == f {
				return i
			}
		}
	}
	return -1
}

func printHelp() {
	fmt.Printf(`%s - Replace port numbers with stable, named .localhost URLs.

%s
  %s             Start the proxy (background daemon)
  %s     Start with HTTP/2 + TLS
  %s              Stop the proxy
  %s            Run your app through the proxy
  %s               Infer name from project, run through proxy
  %s              Print URL for a service
  %s     Register a static route
  %s                    Show active routes
  %s                   Add local CA to system trust store
  %s              Add routes to /etc/hosts
  %s             Remove portless entries from /etc/hosts

%s
  portless proxy start
  portless proxy start --https
  portless myapp next dev
  portless run next dev
  portless get backend
  portless alias my-postgres 5432

%s
  PORTLESS_PORT=<number>        Override the default proxy port
  PORTLESS_APP_PORT=<number>    Use a fixed port for the app
  PORTLESS_HTTPS=1|true         Always enable HTTPS
  PORTLESS_SYNC_HOSTS=1         Auto-sync /etc/hosts
  PORTLESS=0 | PORTLESS=skip    Run command directly without proxy
`,
		bold("portless"),
		bold("Usage:"),
		cyan("portless proxy start"),
		cyan("portless proxy start --https"),
		cyan("portless proxy stop"),
		cyan("portless <name> <cmd>"),
		cyan("portless run <cmd>"),
		cyan("portless get <name>"),
		cyan("portless alias <name> <port>"),
		cyan("portless list"),
		cyan("portless trust"),
		cyan("portless hosts sync"),
		cyan("portless hosts clean"),
		bold("Examples:"),
		bold("Environment variables:"),
	)
}

func printRunHelp() {
	fmt.Printf(`%s - Infer project name and run through the proxy.

%s
  %s

%s
  --force                Override an existing route
  --app-port <number>    Use a fixed port for the app
  --help, -h             Show this help
`,
		bold("portless run"),
		bold("Usage:"),
		cyan("portless run [options] <command...>"),
		bold("Options:"),
	)
}
