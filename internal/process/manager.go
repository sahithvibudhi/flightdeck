package process

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/notify"
)

const (
	// standbyOffset is added to an app's port for the temporary process
	// during zero-downtime restarts. Apps must listen on $PORT for this
	// to work.
	standbyOffset = 10000

	// After this many consecutive crashes the app is marked "crashed"
	// and no further restarts are attempted.
	maxRestarts = 5

	// A process that stays up this long resets its crash counter.
	stableUptime = 60 * time.Second

	healthTimeout  = 60 * time.Second
	healthInterval = 500 * time.Millisecond

	// Log files larger than this are truncated (keeping the tail) on the
	// next start, so a chatty app can't fill the disk.
	maxLogSize  = 5 << 20
	logKeepSize = 512 << 10
)

var restartBackoff = []time.Duration{time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute}

type proc struct {
	cmd       *exec.Cmd // nil for processes adopted after a flightdeck restart
	pid       int
	done      chan struct{}
	startedAt time.Time
	logStart  int64
	expected  bool // guarded by Manager.mu; true when the exit was requested
}

type Manager struct {
	mu       sync.Mutex
	procs    map[string]*proc
	restarts map[string]int

	// CPU use between the last two Sample calls, by app.
	cpuPrev   map[string]cpuReading
	cpuRecent map[string]float64

	database *sql.DB
	dataDir  string

	// ListenTimeout is how long a deploy waits for an app without a
	// health check to accept connections.
	ListenTimeout time.Duration

	// switchRoutes re-points an app's domain routes at a new port.
	// Injected from main so this package stays decoupled from the proxy.
	switchRoutes func(appID string, port int) error
}

func NewManager(database *sql.DB, dataDir string) *Manager {
	return &Manager{
		procs:    make(map[string]*proc),
		restarts: make(map[string]int),
		database: database,
		dataDir:  dataDir,

		ListenTimeout: 20 * time.Second,
	}
}

func (m *Manager) SetRouteSwitcher(fn func(appID string, port int) error) {
	m.switchRoutes = fn
}

/*
AppDir returns the directory an app runs in: its configured work_dir
when deployed from an existing server path, otherwise the managed
directory under the data dir.
*/
func (m *Manager) AppDir(app *db.App) string {
	if app.WorkDir != "" {
		return app.WorkDir
	}
	return filepath.Join(m.dataDir, "apps", app.Name)
}

func (m *Manager) StartApp(app *db.App) error {
	if m.IsRunning(app.ID) {
		return fmt.Errorf("app %s is already running", app.Name)
	}
	if err := m.build(app, app.Port, nil); err != nil {
		return err
	}
	return m.startApp(app)
}

func (m *Manager) startApp(app *db.App) error {
	m.mu.Lock()
	if _, running := m.procs[app.ID]; running {
		m.mu.Unlock()
		return fmt.Errorf("app %s is already running", app.Name)
	}
	m.mu.Unlock()

	p, err := m.launch(app, app.Port)
	if err != nil {
		return err
	}

	m.mu.Lock()
	if _, running := m.procs[app.ID]; running {
		m.mu.Unlock()
		signalGroup(p.pid, syscall.SIGKILL)
		return fmt.Errorf("app %s is already running", app.Name)
	}
	m.procs[app.ID] = p
	m.mu.Unlock()

	// A regular start always runs on the primary port; clear any standby
	// port left over from a zero-downtime deploy and re-point domains.
	if app.ActivePort > 0 && app.ActivePort != app.Port {
		db.SetActivePort(m.database, app.ID, 0)
		if m.switchRoutes != nil {
			m.switchRoutes(app.ID, app.Port)
		}
	}

	db.SetRunningDeployment(m.database, app.ID)
	pid := sql.NullInt64{Int64: int64(p.pid), Valid: true}
	if err := db.UpdateAppStatus(m.database, app.ID, "running", pid); err != nil {
		return fmt.Errorf("update status: %w", err)
	}

	go m.watchProcess(app.ID, p)

	return nil
}

// openLog prepares the app's directory and opens its log for appending.
func (m *Manager) openLog(app *db.App) (*os.File, error) {
	if err := os.MkdirAll(m.AppDir(app), 0755); err != nil {
		return nil, fmt.Errorf("create app dir: %w", err)
	}
	capLog(app.LogPath)
	f, err := os.OpenFile(app.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	return f, nil
}

/*
build runs the app's build command, if it has one. It never touches the
running process: callers build first and only then swap, so a slow or
failing build costs no downtime. Output lands in the app log, and in the
deploy log when a deploy is being watched live.
*/
func (m *Manager) build(app *db.App, port int, deployLog io.Writer) error {
	if app.BuildCmd == "" {
		return nil
	}
	logFile, err := m.openLog(app)
	if err != nil {
		return err
	}
	defer logFile.Close()

	out := io.Writer(logFile)
	if deployLog != nil {
		out = io.MultiWriter(logFile, deployLog)
	}
	fmt.Fprintf(out, "=== Running build: %s ===\n", app.BuildCmd)
	cmd := exec.Command("sh", "-c", app.BuildCmd)
	cmd.Dir = m.AppDir(app)
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.Env = m.buildEnv(app.ID, port)
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(out, "=== Build failed: %v ===\n", err)
		return fmt.Errorf("build command failed: %w", err)
	}
	fmt.Fprintf(out, "=== Build complete ===\n")
	return nil
}

/*
launch starts the app process on the given port. It does not register the
process in the procs map; callers decide how the process participates in
the app lifecycle. A single goroutine owns cmd.Wait and closes done when
the process exits.
*/
func (m *Manager) launch(app *db.App, port int) (*proc, error) {
	logFile, err := m.openLog(app)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(app.StartCmd) == "" {
		logFile.Close()
		return nil, fmt.Errorf("empty start command")
	}
	// Where this process's own output begins, for reporting a failed start.
	logStart, _ := logFile.Seek(0, io.SeekEnd)

	// The start command runs through a shell (like the build command) so
	// quoting, pipes, && and env expansion all work. Setpgid puts the shell
	// and everything it spawns in one process group, so stop/kill reaches
	// the whole tree instead of orphaning grandchildren.
	cmd := exec.Command("sh", "-c", app.StartCmd)
	cmd.Dir = m.AppDir(app)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = m.buildEnv(app.ID, port)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, fmt.Errorf("start process: %w", err)
	}

	p := &proc{
		cmd:       cmd,
		pid:       cmd.Process.Pid,
		done:      make(chan struct{}),
		startedAt: time.Now(),
		logStart:  logStart,
	}

	go func() {
		cmd.Wait()
		logFile.Close()
		close(p.done)
	}()

	return p, nil
}

func (m *Manager) StopApp(appID string) error {
	m.mu.Lock()
	p, running := m.procs[appID]
	if running {
		p.expected = true
	}
	delete(m.restarts, appID)
	m.mu.Unlock()

	if !running {
		// Clear a pending "restarting"/"crashed" state so a stop always
		// lands the app in a clean stopped state.
		return db.UpdateAppStatus(m.database, appID, "stopped", sql.NullInt64{})
	}

	stopProc(p)

	m.mu.Lock()
	if m.procs[appID] == p {
		delete(m.procs, appID)
	}
	m.mu.Unlock()

	return db.UpdateAppStatus(m.database, appID, "stopped", sql.NullInt64{})
}

func stopProc(p *proc) {
	signalGroup(p.pid, syscall.SIGINT)

	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		signalGroup(p.pid, syscall.SIGKILL)
		// Adopted processes are watched by a liveness poller rather than
		// cmd.Wait, so give it a moment to observe the kill.
		select {
		case <-p.done:
		case <-time.After(time.Second):
		}
	}
}

// RestartApp builds first, like a deploy, so a build that fails leaves a
// working app up.
func (m *Manager) RestartApp(app *db.App) error {
	if err := m.build(app, app.Port, nil); err != nil {
		return err
	}
	if err := m.StopApp(app.ID); err != nil {
		return err
	}
	return m.startApp(app)
}

/*
DeployRestart builds and restarts an app to pick up new code. The old
process keeps serving during the build, and stays up if the build fails.

With a health check the swap itself is zero-downtime too: the new process
starts on a standby port, traffic is switched only after the check
passes, and the old process is stopped last. Without one it is a quick
stop and start.

deployLog, when non-nil, receives stage progress and build output so
callers can surface a live view of the deploy.
*/
func (m *Manager) DeployRestart(app *db.App, deployLog io.Writer) error {
	if app.HealthPath != "" && m.IsRunning(app.ID) {
		return m.zeroDowntimeRestart(app, deployLog)
	}

	if err := m.build(app, app.Port, deployLog); err != nil {
		return err
	}
	if m.IsRunning(app.ID) {
		logStage(deployLog, "Stopping old process")
	}
	// Also clears a pending crash restart, which would race this start.
	if err := m.StopApp(app.ID); err != nil {
		return err
	}
	logStage(deployLog, "Starting on port %d", app.Port)
	if err := m.startApp(app); err != nil {
		return err
	}
	return m.waitUp(app, deployLog)
}

// copyOutput adds what a process printed to the deploy log, so a failed
// start explains itself there.
func copyOutput(app *db.App, p *proc, deployLog io.Writer) {
	if deployLog == nil {
		return
	}
	f, err := os.Open(app.LogPath)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(p.logStart, io.SeekStart); err != nil {
		return
	}
	io.Copy(deployLog, io.LimitReader(f, 16<<10))
}

/*
waitUp makes "deployed" mean something: it returns once the app accepts
connections on its port, and fails if the process exits first. An app
that stays up without listening (a worker, or one that ignores $PORT)
passes with a note in the log.
*/
func (m *Manager) waitUp(app *db.App, deployLog io.Writer) error {
	m.mu.Lock()
	p := m.procs[app.ID]
	m.mu.Unlock()
	if p == nil {
		return errExited
	}
	exited := func() error {
		copyOutput(app, p, deployLog)
		return fmt.Errorf("%w (%s); anything it printed is in the log", errExited, p.cmd.ProcessState)
	}
	addr := fmt.Sprintf("localhost:%d", app.Port)
	deadline := time.After(m.ListenTimeout)
	for {
		select {
		case <-p.done:
			return exited()
		case <-deadline:
			logStage(deployLog, "Running, but nothing is listening on port %d. Web apps must use the PORT variable", app.Port)
			return nil
		case <-time.After(200 * time.Millisecond):
			if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
				conn.Close()
				// Something else may hold the port while the app dies on
				// "address in use", so make sure ours is still alive.
				select {
				case <-p.done:
					return exited()
				case <-time.After(300 * time.Millisecond):
					return nil
				}
			}
		}
	}
}

var errExited = errors.New("the app exited right after starting")

// logStage writes a deploy progress line, tolerating a nil writer.
func logStage(w io.Writer, format string, args ...interface{}) {
	if w == nil {
		return
	}
	fmt.Fprintf(w, "=== "+format+" ===\n", args...)
}

func (m *Manager) zeroDowntimeRestart(app *db.App, deployLog io.Writer) error {
	oldPort := app.EffectivePort()
	newPort := app.Port
	if newPort == oldPort {
		newPort = app.Port + standbyOffset
	}

	if err := m.build(app, newPort, deployLog); err != nil {
		return err
	}
	logStage(deployLog, "Starting new process on standby port %d", newPort)
	p, err := m.launch(app, newPort)
	if err != nil {
		return err
	}

	logStage(deployLog, "Waiting for health check on %s", app.HealthPath)
	if err := waitHealthy(newPort, app.HealthPath, p.done); err != nil {
		signalGroup(p.cmd.Process.Pid, syscall.SIGKILL)
		copyOutput(app, p, deployLog)
		return fmt.Errorf("new version failed its health check: %w", err)
	}

	// The new process is healthy: switch traffic, then retire the old one.
	logStage(deployLog, "Healthy, switching traffic to port %d", newPort)
	if m.switchRoutes != nil {
		if err := m.switchRoutes(app.ID, newPort); err != nil {
			signalGroup(p.cmd.Process.Pid, syscall.SIGKILL)
			return fmt.Errorf("failed to switch routes, old process still serving: %w", err)
		}
	}

	activePort := newPort
	if newPort == app.Port {
		activePort = 0
	}
	db.SetActivePort(m.database, app.ID, activePort)

	m.mu.Lock()
	old := m.procs[app.ID]
	if old != nil {
		old.expected = true
	}
	delete(m.restarts, app.ID) // crashes of the old version don't count against this one
	m.procs[app.ID] = p
	m.mu.Unlock()

	go m.watchProcess(app.ID, p)

	if old != nil {
		logStage(deployLog, "Stopping old process")
		stopProc(old)
	}

	db.SetRunningDeployment(m.database, app.ID)
	pid := sql.NullInt64{Int64: int64(p.cmd.Process.Pid), Valid: true}
	return db.UpdateAppStatus(m.database, app.ID, "running", pid)
}

func waitHealthy(port int, path string, died <-chan struct{}) error {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(healthTimeout)

	for time.Now().Before(deadline) {
		select {
		case <-died:
			return fmt.Errorf("process exited before becoming healthy")
		default:
		}
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 400 {
				return nil
			}
		}
		time.Sleep(healthInterval)
	}
	return fmt.Errorf("health check %s did not pass within %s", url, healthTimeout)
}

func (m *Manager) IsRunning(appID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.procs[appID]
	return ok
}

// How often an adopted process is checked for exit. A stop waits for the
// next check, so a long interval would be downtime during a deploy. The
// check is a single cheap syscall.
const adoptedPollInterval = 100 * time.Millisecond

func (m *Manager) RestoreRunning() error {
	apps, err := db.ListApps(m.database)
	if err != nil {
		return err
	}
	for _, app := range apps {
		if app.Status != "running" && app.Status != "restarting" {
			continue
		}
		a := app

		// App processes survive flightdeck restarts and upgrades. If the
		// recorded process is still alive, adopt it instead of spawning a
		// duplicate that would lose the port-bind fight.
		if a.PID.Valid && pidAlive(int(a.PID.Int64)) {
			m.adopt(a.ID, int(a.PID.Int64))
			continue
		}

		// Skip the build on restore: a reboot shouldn't re-run every
		// app's npm install. Builds happen on deploy, pull, and
		// explicit start/restart.
		if err := m.startApp(&a); err != nil {
			fmt.Fprintf(os.Stderr, "failed to restore app %s: %v\n", app.Name, err)
		}
	}
	return nil
}

/*
adopt registers an already-running process (from before a flightdeck
restart) so stop/restart/metrics keep working. We can't cmd.Wait a
process we didn't spawn, so a poller watches liveness instead.
*/
func (m *Manager) adopt(appID string, pid int) {
	p := &proc{
		pid:       pid,
		done:      make(chan struct{}),
		startedAt: time.Now(),
	}

	m.mu.Lock()
	if _, running := m.procs[appID]; running {
		m.mu.Unlock()
		return
	}
	m.procs[appID] = p
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(adoptedPollInterval)
		defer ticker.Stop()
		for range ticker.C {
			if !pidAlive(pid) {
				close(p.done)
				return
			}
		}
	}()

	go m.watchProcess(appID, p)
}

func pidAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

/*
signalGroup signals the entire process group so children spawned by the
start command's shell receive it too. Falls back to the single process
if the group signal fails.
*/
func signalGroup(pid int, sig syscall.Signal) {
	if err := syscall.Kill(-pid, sig); err != nil {
		syscall.Kill(pid, sig)
	}
}

/*
watchProcess reacts to a process exiting. If this proc is still the
app's current process it is deregistered; an exit that wasn't requested
(crash) triggers restart-with-backoff, giving up after maxRestarts
consecutive quick failures.
*/
func (m *Manager) watchProcess(appID string, p *proc) {
	<-p.done

	m.mu.Lock()
	expected := p.expected
	current := m.procs[appID] == p
	if current {
		delete(m.procs, appID)
	}
	// Counted together with the removal, so nobody sees an app that is
	// neither running nor crashing.
	attempt := 0
	if current && !expected {
		if time.Since(p.startedAt) > stableUptime {
			m.restarts[appID] = 0
		}
		attempt = m.restarts[appID]
		m.restarts[appID] = attempt + 1
	}
	m.mu.Unlock()

	// Nothing to do when a deploy replaced this process, or StopApp ended
	// it. StopApp records the status itself: writing it here too could
	// land after a restart had already marked the app running.
	if !current || expected {
		return
	}

	m.handleCrash(appID, attempt)
}

// handleCrash restarts an app that crashed attempt times in a row before.
func (m *Manager) handleCrash(appID string, attempt int) {
	if attempt >= maxRestarts {
		db.UpdateAppStatus(m.database, appID, "crashed", sql.NullInt64{})
		m.appendAppLog(appID, fmt.Sprintf("=== Still crashing after %d restart attempts, giving up. Fix the app and press Start. ===", maxRestarts))
		if app, err := db.GetApp(m.database, appID); err == nil {
			notify.Go(m.database, "App crashed: "+app.Name,
				fmt.Sprintf("Gave up after %d restart attempts. Check the logs and press Start.", maxRestarts))
		}
		return
	}

	delay := restartBackoff[attempt]
	db.UpdateAppStatus(m.database, appID, "restarting", sql.NullInt64{})
	m.appendAppLog(appID, fmt.Sprintf("=== Process exited unexpectedly, restarting in %s (attempt %d/%d) ===", delay, attempt+1, maxRestarts))

	time.AfterFunc(delay, func() {
		app, err := db.GetApp(m.database, appID)
		if err != nil {
			return // app was deleted
		}
		if app.Status != "restarting" {
			return // user intervened (stopped or started it manually)
		}
		if err := m.startApp(app); err != nil {
			db.UpdateAppStatus(m.database, appID, "crashed", sql.NullInt64{})
		}
	})
}

func (m *Manager) appendAppLog(appID, line string) {
	app, err := db.GetApp(m.database, appID)
	if err != nil {
		return
	}
	f, err := os.OpenFile(app.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}

/*
capLog keeps log files bounded: once a log passes maxLogSize it is
rewritten in place keeping only the most recent logKeepSize bytes.
*/
func capLog(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= maxLogSize {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	buf := make([]byte, logKeepSize)
	n, err := f.ReadAt(buf, info.Size()-logKeepSize)
	f.Close()
	if err != nil && n == 0 {
		return
	}
	os.WriteFile(path, buf[:n], 0644)
}

func (m *Manager) buildEnv(appID string, port int) []string {
	env := os.Environ()
	// Static sites start with "flightdeck static", wherever we live.
	if exe, err := os.Executable(); err == nil {
		env = append(env, "PATH="+os.Getenv("PATH")+":"+filepath.Dir(exe))
	}
	env = append(env, fmt.Sprintf("PORT=%d", port))

	envs, err := db.ListEnvs(m.database, appID)
	if err != nil {
		return env
	}
	for _, e := range envs {
		env = append(env, fmt.Sprintf("%s=%s", e.Key, e.Value))
	}
	return env
}
