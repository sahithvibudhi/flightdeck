package proxy

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type Caddy struct {
	mu      sync.Mutex // one start at a time
	cmd     *exec.Cmd
	dataDir string
}

func NewCaddy(dataDir string) *Caddy {
	return &Caddy{dataDir: dataDir}
}

/*
IsRunning reports whether a Caddy instance is answering on the admin
API — ours or one started by a previous flightdeck process.
*/
func (c *Caddy) IsRunning() bool {
	resp, err := http.Get("http://localhost:2019/config/")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

func (c *Caddy) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.IsRunning() {
		return nil
	}

	if _, err := exec.LookPath("caddy"); err != nil {
		return fmt.Errorf("caddy binary not found in PATH")
	}

	configPath := filepath.Join(c.dataDir, "caddy", "caddy.json")

	if err := c.writeDefaultConfig(configPath); err != nil {
		return err
	}

	c.cmd = exec.Command("caddy", "run", "--config", configPath)
	// Its own process group, so Ctrl-C on flightdeck doesn't reach it.
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.cmd.Stdout = os.Stdout
	c.cmd.Stderr = os.Stderr

	if err := c.cmd.Start(); err != nil {
		return fmt.Errorf("start caddy: %w", err)
	}

	go c.cmd.Wait()

	if err := c.waitReady(5 * time.Second); err != nil {
		c.cmd.Process.Kill()
		return fmt.Errorf("caddy failed to become ready: %w", err)
	}

	return nil
}

/*
waitReady polls the Caddy admin API until it responds or the
timeout expires. This prevents race conditions where domain
routes are registered before Caddy is listening.
*/
func (c *Caddy) waitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get("http://localhost:2019/config/")
		if err == nil {
			resp.Body.Close()
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out after %s", timeout)
}

/*
Supervise restarts Caddy if it goes away and calls onRestart so routes
can be registered again. There is deliberately no Stop: Caddy serves the
apps' domains, so it outlives flightdeck just like the apps do, and the
next start adopts it through the admin API.
*/
func (c *Caddy) Supervise(interval time.Duration, onRestart func()) {
	for range time.Tick(interval) {
		if c.IsRunning() {
			continue
		}
		if err := c.Start(); err == nil {
			log.Println("caddy was not running, started it again")
			onRestart()
		}
	}
}

func (c *Caddy) writeDefaultConfig(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}

	config := map[string]interface{}{
		"admin": map[string]interface{}{
			"listen": "localhost:2019",
		},
		"apps": map[string]interface{}{
			"http": map[string]interface{}{
				"servers": map[string]interface{}{
					"srv0": map[string]interface{}{
						"listen": []string{":80", ":443"},
						"routes": []interface{}{},
					},
				},
			},
		},
	}

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0644)
}
