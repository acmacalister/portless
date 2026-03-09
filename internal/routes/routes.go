package routes

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/acmacalister/portless/internal/utils"
)

const (
// StaleLockThresholdMs is the age in milliseconds after which a lock directory
	// is considered stale and can be forcibly removed.
	StaleLockThresholdMs = 10000
// LockMaxRetries is the number of attempts to acquire the file lock.
	LockMaxRetries       = 20
// LockRetryDelayMs is the delay between lock acquisition attempts.
	LockRetryDelayMs     = 50

// FileMode is the default file permission for route data files.
	FileMode       os.FileMode = 0644
// DirMode is the default directory permission for the state directory.
	DirMode        os.FileMode = 0755
// SystemDirMode is the directory permission used for the system-wide state directory.
	SystemDirMode  os.FileMode = 0o1777
// SystemFileMode is the file permission used when running under the system state directory.
	SystemFileMode os.FileMode = 0666

// SystemStateDir is the default state directory for privileged (port < 1024) proxy instances.
	SystemStateDir = "/tmp/portless"
)

// RouteMapping is a single route entry persisted in routes.json.
type RouteMapping struct {
	// Hostname is the .localhost hostname (e.g. "myapp.localhost").
	Hostname string `json:"hostname"`
	// Port is the local port the app listens on.
	Port     int    `json:"port"`
	// Pid is the process ID that registered the route. Zero for aliases.
	Pid      int    `json:"pid"`
}

// RouteConflictError is returned by [RouteStore.AddRoute] when a hostname is
// already registered by a running process and --force was not specified.
type RouteConflictError struct {
	Hostname    string
	ExistingPid int
}

// Error implements the error interface.
func (e *RouteConflictError) Error() string {
	return fmt.Sprintf("%q is already registered by a running process (PID %d). Use --force to override.",
		e.Hostname, e.ExistingPid)
}

// RouteStore manages the persistent route table stored as a JSON file with
// directory-based locking.
type RouteStore struct {
	Dir          string
	routesPath   string
	lockPath     string
	PidPath      string
	PortFilePath string
	onWarning    func(string)
}

// RouteStoreOptions configures a [RouteStore].
type RouteStoreOptions struct {
	// OnWarning is called with human-readable messages for non-fatal issues
	// such as corrupted route files.
	OnWarning func(string)
}

// NewRouteStore creates a RouteStore rooted at dir.
func NewRouteStore(dir string, opts *RouteStoreOptions) *RouteStore {
	s := &RouteStore{
		Dir:          dir,
		routesPath:   filepath.Join(dir, "routes.json"),
		lockPath:     filepath.Join(dir, "routes.lock"),
		PidPath:      filepath.Join(dir, "proxy.pid"),
		PortFilePath: filepath.Join(dir, "proxy.port"),
	}
	if opts != nil {
		s.onWarning = opts.OnWarning
	}
	return s
}

func (s *RouteStore) isSystemDir() bool {
	return s.Dir == SystemStateDir
}

func (s *RouteStore) dirMode() os.FileMode {
	if s.isSystemDir() {
		return SystemDirMode
	}
	return DirMode
}

func (s *RouteStore) fileMode() os.FileMode {
	if s.isSystemDir() {
		return SystemFileMode
	}
	return FileMode
}

// EnsureDir creates the state directory if it does not exist and fixes permissions.
func (s *RouteStore) EnsureDir() {
	if _, err := os.Stat(s.Dir); os.IsNotExist(err) {
		_ = os.MkdirAll(s.Dir, s.dirMode())
	}
	_ = os.Chmod(s.Dir, s.dirMode())
	utils.FixOwnership(s.Dir)
}

// GetRoutesPath returns the filesystem path to routes.json.
func (s *RouteStore) GetRoutesPath() string {
	return s.routesPath
}

func (s *RouteStore) acquireLock() bool {
	for i := 0; i < LockMaxRetries; i++ {
		err := os.Mkdir(s.lockPath, 0755)
		if err == nil {
			return true
		}
		if os.IsExist(err) {
			info, statErr := os.Stat(s.lockPath)
			if statErr != nil {
				continue
			}
			if time.Since(info.ModTime()).Milliseconds() > StaleLockThresholdMs {
				_ = os.RemoveAll(s.lockPath)
				continue
			}
			time.Sleep(time.Duration(LockRetryDelayMs) * time.Millisecond)
		} else {
			return false
		}
	}
	return false
}

func (s *RouteStore) releaseLock() {
	_ = os.RemoveAll(s.lockPath)
}

func isProcessAlive(pid int) bool {
	if pid == 0 {
		return true
	}
	err := syscall.Kill(pid, 0)
	return err == nil
}

func isValidRoute(raw map[string]interface{}) (*RouteMapping, bool) {
	hostname, ok1 := raw["hostname"].(string)
	portF, ok2 := raw["port"].(float64)
	pidF, ok3 := raw["pid"].(float64)
	if !ok1 || !ok2 || !ok3 {
		return nil, false
	}
	return &RouteMapping{
		Hostname: hostname,
		Port:     int(portF),
		Pid:      int(pidF),
	}, true
}

// LoadRoutes reads routes from disk, discards entries whose process is no
// longer alive, and optionally persists the cleanup. Returns nil if the file
// does not exist or is unreadable.
func (s *RouteStore) LoadRoutes(persistCleanup bool) []RouteMapping {
	if _, err := os.Stat(s.routesPath); os.IsNotExist(err) {
		return nil
	}
	data, err := os.ReadFile(s.routesPath)
	if err != nil {
		return nil
	}

	var parsed interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		if s.onWarning != nil {
			s.onWarning(fmt.Sprintf("Corrupted routes file (invalid JSON): %s", s.routesPath))
		}
		return nil
	}

	arr, ok := parsed.([]interface{})
	if !ok {
		if s.onWarning != nil {
			s.onWarning(fmt.Sprintf("Corrupted routes file (expected array): %s", s.routesPath))
		}
		return nil
	}

	var routes []RouteMapping
	for _, item := range arr {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		r, valid := isValidRoute(m)
		if valid {
			routes = append(routes, *r)
		}
	}

	var alive []RouteMapping
	for _, r := range routes {
		if r.Pid == 0 || isProcessAlive(r.Pid) {
			alive = append(alive, r)
		}
	}

	if persistCleanup && len(alive) != len(routes) {
		data, err := json.MarshalIndent(alive, "", "  ")
		if err == nil {
			_ = os.WriteFile(s.routesPath, data, s.fileMode())
		}
	}

	return alive
}

func (s *RouteStore) saveRoutes(routes []RouteMapping) {
	if routes == nil {
		routes = []RouteMapping{}
	}
	data, _ := json.MarshalIndent(routes, "", "  ")
	_ = os.WriteFile(s.routesPath, data, s.fileMode())
	utils.FixOwnership(s.routesPath)
}

// AddRoute registers a hostname->port mapping. If force is false and another
// running process already owns the hostname, a [RouteConflictError] is returned.
func (s *RouteStore) AddRoute(hostname string, port int, pid int, force bool) error {
	s.EnsureDir()
	if !s.acquireLock() {
		return fmt.Errorf("failed to acquire route lock")
	}
	defer s.releaseLock()

	routes := s.LoadRoutes(true)
	for _, r := range routes {
		if r.Hostname == hostname && r.Pid != pid && isProcessAlive(r.Pid) && !force {
			return &RouteConflictError{Hostname: hostname, ExistingPid: r.Pid}
		}
	}

	var filtered []RouteMapping
	for _, r := range routes {
		if r.Hostname != hostname {
			filtered = append(filtered, r)
		}
	}
	filtered = append(filtered, RouteMapping{Hostname: hostname, Port: port, Pid: pid})
	s.saveRoutes(filtered)
	return nil
}

// RemoveRoute deletes the route for hostname from the store.
func (s *RouteStore) RemoveRoute(hostname string) error {
	s.EnsureDir()
	if !s.acquireLock() {
		return fmt.Errorf("failed to acquire route lock")
	}
	defer s.releaseLock()

	routes := s.LoadRoutes(true)
	var filtered []RouteMapping
	for _, r := range routes {
		if r.Hostname != hostname {
			filtered = append(filtered, r)
		}
	}
	s.saveRoutes(filtered)
	return nil
}
