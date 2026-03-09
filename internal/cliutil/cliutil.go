package cliutil

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// DefaultProxyPort is the port the proxy listens on when PORTLESS_PORT is unset.
	DefaultProxyPort         = 1355
	// PrivilegedPortThreshold is the boundary below which ports require root.
	PrivilegedPortThreshold  = 1024
	// SystemStateDir is the state directory used for privileged proxy instances.
	SystemStateDir           = "/tmp/portless"
	// MinAppPort is the lower bound of the ephemeral port range for apps.
	MinAppPort               = 4000
	// MaxAppPort is the upper bound of the ephemeral port range for apps.
	MaxAppPort               = 4999
	// RandomPortAttempts is how many random ports to try before falling back to sequential scan.
	RandomPortAttempts       = 50
	// SocketTimeoutMs is the timeout for HTTP health checks against the proxy.
	SocketTimeoutMs          = 500
	// LsofTimeoutMs is the timeout for lsof process lookups.
	LsofTimeoutMs            = 5000
	// WaitForProxyMaxAttempts is the number of retries when waiting for the proxy to start.
	WaitForProxyMaxAttempts  = 20
	// WaitForProxyIntervalMs is the delay between proxy readiness checks.
	WaitForProxyIntervalMs   = 250
	// PortlessHeader is the HTTP header the proxy sets to identify itself.
	PortlessHeader           = "X-Portless"
	// TLSMarkerFile is the filename that marks TLS mode in the state directory.
	TLSMarkerFile            = "proxy.tls"
)

// SignalCodes maps Unix signals to their numeric exit code offsets.
var SignalCodes = map[syscall.Signal]int{
	syscall.SIGHUP:  1,
	syscall.SIGINT:  2,
	syscall.SIGQUIT: 3,
	syscall.SIGABRT: 6,
	syscall.SIGKILL: 9,
	syscall.SIGTERM: 15,
}

// UserStateDir returns the per-user state directory (~/.portless).
func UserStateDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".portless")
}

// GetDefaultPort returns the proxy port from PORTLESS_PORT or [DefaultProxyPort].
func GetDefaultPort() int {
	if envPort := os.Getenv("PORTLESS_PORT"); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil && p >= 1 && p <= 65535 {
			return p
		}
	}
	return DefaultProxyPort
}

// ResolveStateDir picks the state directory based on port privilege level and
// the PORTLESS_STATE_DIR environment variable.
func ResolveStateDir(port int) string {
	if dir := os.Getenv("PORTLESS_STATE_DIR"); dir != "" {
		return dir
	}
	if port < PrivilegedPortThreshold {
		return SystemStateDir
	}
	return UserStateDir()
}

// ReadPortFromDir reads the proxy port number from the proxy.port file in dir.
func ReadPortFromDir(dir string) (int, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "proxy.port"))
	if err != nil {
		return 0, false
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, false
	}
	return p, true
}

// ReadTlsMarker returns true if the TLS marker file exists in dir.
func ReadTlsMarker(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, TLSMarkerFile))
	return err == nil
}

// WriteTlsMarker creates or removes the TLS marker file in dir.
func WriteTlsMarker(dir string, enabled bool) {
	markerPath := filepath.Join(dir, TLSMarkerFile)
	if enabled {
		_ = os.WriteFile(markerPath, []byte("1"), 0644)
	} else {
		_ = os.Remove(markerPath)
	}
}

// IsHttpsEnvEnabled returns true when PORTLESS_HTTPS is set to "1" or "true".
func IsHttpsEnvEnabled() bool {
	val := os.Getenv("PORTLESS_HTTPS")
	return val == "1" || val == "true"
}

// DiscoveredState holds the result of auto-discovering the proxy's state directory,
// port, and TLS mode.
type DiscoveredState struct {
	Dir  string
	Port int
	TLS  bool
}

// DiscoverState locates a running proxy by checking the user state directory,
// system state directory, and PORTLESS_STATE_DIR.
func DiscoverState() DiscoveredState {
	if dir := os.Getenv("PORTLESS_STATE_DIR"); dir != "" {
		port, ok := ReadPortFromDir(dir)
		if !ok {
			port = GetDefaultPort()
		}
		return DiscoveredState{Dir: dir, Port: port, TLS: ReadTlsMarker(dir)}
	}

	userDir := UserStateDir()
	if port, ok := ReadPortFromDir(userDir); ok {
		tlsMode := ReadTlsMarker(userDir)
		if IsProxyRunning(port, tlsMode) {
			return DiscoveredState{Dir: userDir, Port: port, TLS: tlsMode}
		}
	}

	if port, ok := ReadPortFromDir(SystemStateDir); ok {
		tlsMode := ReadTlsMarker(SystemStateDir)
		if IsProxyRunning(port, tlsMode) {
			return DiscoveredState{Dir: SystemStateDir, Port: port, TLS: tlsMode}
		}
	}

	defaultPort := GetDefaultPort()
	return DiscoveredState{Dir: ResolveStateDir(defaultPort), Port: defaultPort, TLS: false}
}

// FindFreePort returns a free port in the default app port range.
func FindFreePort() (int, error) {
	return FindFreePortRange(MinAppPort, MaxAppPort)
}

// FindFreePortRange finds a free TCP port in [minPort, maxPort] by trying
// random ports first, then scanning sequentially.
func FindFreePortRange(minPort, maxPort int) (int, error) {
	if minPort > maxPort {
		return 0, fmt.Errorf("minPort (%d) must be <= maxPort (%d)", minPort, maxPort)
	}

	tryPort := func(port int) bool {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err != nil {
			return false
		}
		_ = ln.Close()
		return true
	}

	for i := 0; i < RandomPortAttempts; i++ {
		port := minPort + rand.Intn(maxPort-minPort+1)
		if tryPort(port) {
			return port, nil
		}
	}

	for port := minPort; port <= maxPort; port++ {
		if tryPort(port) {
			return port, nil
		}
	}

	return 0, fmt.Errorf("no free port found in range %d-%d", minPort, maxPort)
}

// IsProxyRunning returns true if a portless proxy is listening on port.
func IsProxyRunning(port int, useTLS bool) bool {
	timeout := time.Duration(SocketTimeoutMs) * time.Millisecond
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	url := fmt.Sprintf("%s://127.0.0.1:%d/", scheme, port)
	req, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return false
	}

	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.Header.Get(PortlessHeader) == "1"
}

// FindPidOnPort uses lsof to find the process listening on a TCP port.
// Returns -1 if the process cannot be found.
func FindPidOnPort(port int) int {
	out, err := exec.Command("lsof", "-ti", fmt.Sprintf("tcp:%d", port), "-sTCP:LISTEN").Output()
	if err != nil {
		return -1
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		return -1
	}
	pid, err := strconv.Atoi(lines[0])
	if err != nil {
		return -1
	}
	return pid
}

// WaitForProxy polls until the proxy is ready on the given port.
func WaitForProxy(port int, useTLS bool) bool {
	return WaitForProxyWithOpts(port, useTLS, WaitForProxyMaxAttempts, WaitForProxyIntervalMs)
}

// WaitForProxyWithOpts polls for a running proxy with configurable retry parameters.
func WaitForProxyWithOpts(port int, useTLS bool, maxAttempts, intervalMs int) bool {
	for i := 0; i < maxAttempts; i++ {
		time.Sleep(time.Duration(intervalMs) * time.Millisecond)
		if IsProxyRunning(port, useTLS) {
			return true
		}
	}
	return false
}

func shellEscape(arg string) string {
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func collectBinPaths(cwd string) []string {
	var dirs []string
	dir := cwd
	for {
		bin := filepath.Join(dir, "node_modules", ".bin")
		if _, err := os.Stat(bin); err == nil {
			dirs = append(dirs, bin)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return dirs
}

func augmentedPath(env map[string]string) string {
	base := ""
	if env != nil {
		base = env["PATH"]
	}
	if base == "" {
		base = os.Getenv("PATH")
	}
	cwd, _ := os.Getwd()
	bins := collectBinPaths(cwd)
	if len(bins) > 0 {
		return strings.Join(bins, string(filepath.ListSeparator)) + string(filepath.ListSeparator) + base
	}
	return base
}

// SpawnCommand spawns a command through /bin/sh with signal forwarding.
// It blocks until the child exits and calls os.Exit with the appropriate code.
func SpawnCommand(commandArgs []string, env map[string]string, onCleanup func()) {
	if env == nil {
		env = envToMap()
	}
	env["PATH"] = augmentedPath(env)

	shellCmd := make([]string, len(commandArgs))
	for i, arg := range commandArgs {
		shellCmd[i] = shellEscape(arg)
	}

	cmd := exec.Command("/bin/sh", "-c", strings.Join(shellCmd, " "))
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = mapToEnv(env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to run command: %s\n", err)
		if onCleanup != nil {
			onCleanup()
		}
		os.Exit(1)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	select {
	case sig := <-sigCh:
		_ = cmd.Process.Signal(sig)
		signal.Stop(sigCh)
		if onCleanup != nil {
			onCleanup()
		}
		<-done
		if s, ok := sig.(syscall.Signal); ok {
			code := 128 + SignalCodes[s]
			if code == 128 {
				code = 128 + 15
			}
			os.Exit(code)
		}
		os.Exit(1)

	case err := <-done:
		signal.Stop(sigCh)
		if onCleanup != nil {
			onCleanup()
		}
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				os.Exit(exitErr.ExitCode())
			}
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func envToMap() map[string]string {
	m := make(map[string]string)
	for _, e := range os.Environ() {
		if idx := strings.IndexByte(e, '='); idx >= 0 {
			m[e[:idx]] = e[idx+1:]
		}
	}
	return m
}

func mapToEnv(m map[string]string) []string {
	env := make([]string, 0, len(m))
	for k, v := range m {
		env = append(env, k+"="+v)
	}
	return env
}

// Framework port flag injection

type frameworkConfig struct {
	strictPort bool
}

var frameworksNeedingPort = map[string]frameworkConfig{
	"vite":         {strictPort: true},
	"react-router": {strictPort: true},
	"astro":        {strictPort: false},
	"ng":           {strictPort: false},
	"react-native": {strictPort: false},
	"expo":         {strictPort: false},
}

// InjectFrameworkFlags appends --port, --strictPort, and --host flags for
// known frameworks (Vite, Astro, Angular, Expo, React Router) when not already
// present.
func InjectFrameworkFlags(commandArgs []string, port int) []string {
	if len(commandArgs) == 0 {
		return commandArgs
	}

	cmd := commandArgs[0]
	basename := filepath.Base(cmd)
	fw, ok := frameworksNeedingPort[basename]
	if !ok {
		return commandArgs
	}

	hasPort := false
	hasHost := false
	for _, arg := range commandArgs {
		if arg == "--port" {
			hasPort = true
		}
		if arg == "--host" {
			hasHost = true
		}
	}

	if !hasPort {
		commandArgs = append(commandArgs, "--port", strconv.Itoa(port))
		if fw.strictPort {
			commandArgs = append(commandArgs, "--strictPort")
		}
	}

	if !hasHost {
		hostValue := "127.0.0.1"
		if basename == "expo" {
			hostValue = "localhost"
		}
		commandArgs = append(commandArgs, "--host", hostValue)
	}

	return commandArgs
}

// Prompt prints question to stdout and reads a line from stdin.
func Prompt(question string) string {
	fmt.Print(question)
	scanner := bufio.NewScanner(os.Stdin)
	if scanner.Scan() {
		return strings.TrimSpace(strings.ToLower(scanner.Text()))
	}
	return ""
}

// AppPortFromEnv reads a fixed app port from PORTLESS_APP_PORT.
func AppPortFromEnv() (int, bool) {
	envVal := os.Getenv("PORTLESS_APP_PORT")
	if envVal == "" {
		return 0, false
	}
	port, err := strconv.Atoi(envVal)
	if err != nil || port < 1 || port > 65535 {
		fmt.Fprintf(os.Stderr, "Error: Invalid PORTLESS_APP_PORT=%q. Must be 1-65535.\n", envVal)
		os.Exit(1)
	}
	return port, true
}
