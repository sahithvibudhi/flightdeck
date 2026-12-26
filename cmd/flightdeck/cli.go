package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sahithvibudhi/flightdeck/internal/api"
	"github.com/sahithvibudhi/flightdeck/internal/auth"
	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/setup"
	"github.com/sahithvibudhi/flightdeck/internal/static"
	"github.com/sahithvibudhi/flightdeck/internal/upgrade"
	"golang.org/x/term"
)

var errNotSetUp = errors.New("setup isn't complete yet; finish it in the browser with: sudo flightdeck setup-code")

const usage = `flightdeck: deploy and run apps on this server

Apps:
  flightdeck status [--json]             what is running, and what is wrong (exit 1 if anything is)
  flightdeck deploy <repo-url> [name]    put a repository online
  flightdeck deploy <app>                pull, build, and restart an app
  flightdeck logs <app>                  the end of an app's log
  flightdeck connect [read|deploy|admin] let a coding agent manage this server (default deploy)

Server:
  flightdeck                  start the server (what the systemd service runs)
  flightdeck version          print the version
  flightdeck upgrade          install the latest release and restart the service
  flightdeck upgrade --check  only report whether a newer release exists
  flightdeck setup-code       print the one-time code for browser setup
  flightdeck reset-password   set a new admin password
  flightdeck static [dir]     serve a directory on $PORT (used for static sites)
  flightdeck help             show this help

Environment:
  FLIGHTDECK_DATA_DIR         data directory (default /var/flightdeck)
`

/*
runCLI handles subcommands. It returns false when the arguments mean
"start the server", so main carries on as before; a bare flightdeck
keeps working exactly as the systemd unit expects.
*/
func runCLI(args []string, dataDir string) bool {
	if len(args) == 0 || args[0] == "serve" {
		return false
	}

	var err error
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println("flightdeck", api.Version)
	case "help", "--help", "-h":
		fmt.Print(usage)
	case "upgrade":
		err = cmdUpgrade(args[1:])
	case "status":
		err = cmdStatus(dataDir, args[1:])
	case "deploy":
		err = cmdDeploy(dataDir, args[1:])
	case "logs":
		err = cmdLogs(dataDir, args[1:])
	case "connect":
		err = cmdConnect(dataDir, args[1:])
	case "static":
		err = cmdStatic(args[1:])
	case "setup-code":
		err = cmdSetupCode(dataDir)
	case "reset-password":
		err = cmdResetPassword(dataDir)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	return true
}

func cmdStatic(args []string) error {
	dir, port := ".", os.Getenv("PORT")
	if len(args) > 0 {
		dir = args[0]
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if port == "" {
		port = "8080"
	}
	fmt.Printf("serving %s on port %s\n", dir, port)
	return http.ListenAndServe(":"+port, static.Handler(dir))
}

func cmdUpgrade(args []string) error {
	check, force := false, false
	for _, a := range args {
		switch a {
		case "--check":
			check = true
		case "--force":
			force = true
		default:
			return fmt.Errorf("unknown flag %s (use --check or --force)", a)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	latest, err := upgrade.Latest(ctx)
	if err != nil {
		return err
	}
	current := api.Version
	newer := upgrade.Newer(current, latest)

	if check {
		if newer {
			fmt.Printf("%s is available (you have %s). Run: sudo flightdeck upgrade\n", latest, current)
		} else {
			fmt.Printf("flightdeck %s is the latest release\n", current)
		}
		return nil
	}
	if !newer && !force {
		fmt.Printf("flightdeck %s is the latest release, nothing to do\n", current)
		return nil
	}

	if runtime.GOOS != "linux" {
		return fmt.Errorf("releases are built for Linux only")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}

	fmt.Printf("Downloading %s for %s...\n", latest, runtime.GOARCH)
	bin, err := upgrade.Download(ctx, latest, runtime.GOARCH)
	if err != nil {
		return err
	}
	fmt.Println("Checksum verified.")

	if err := upgrade.Replace(exe, bin); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("%v\nrun it as root: sudo flightdeck upgrade", err)
		}
		return err
	}
	fmt.Printf("Installed %s to %s\n", latest, exe)

	// Apps are plain processes that flightdeck re-adopts on start, so a
	// service restart doesn't interrupt them.
	if serviceActive() {
		if out, err := exec.Command("systemctl", "restart", "flightdeck").CombinedOutput(); err != nil {
			return fmt.Errorf("installed, but restarting the service failed: %v %s", err, strings.TrimSpace(string(out)))
		}
		fmt.Println("Restarted the flightdeck service. Your apps kept running.")
	} else {
		fmt.Println("Restart flightdeck to start using it. Your apps keep running across the restart.")
	}
	return nil
}

func serviceActive() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	return exec.Command("systemctl", "is-active", "--quiet", "flightdeck").Run() == nil
}

func cmdSetupCode(dataDir string) error {
	b, err := os.ReadFile(filepath.Join(dataDir, "setup-code"))
	if err == nil {
		fmt.Println(strings.TrimSpace(string(b)))
		return nil
	}
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("permission denied; run: sudo flightdeck setup-code")
	}

	database, derr := openDB(dataDir)
	if derr == nil {
		defer database.Close()
		if !setup.NeedsSetup(database) {
			return fmt.Errorf("setup is already complete; log in, or run: sudo flightdeck reset-password")
		}
	}
	return fmt.Errorf("no setup code yet; start flightdeck first (sudo systemctl start flightdeck), then run this again")
}

func cmdResetPassword(dataDir string) error {
	database, err := openDB(dataDir)
	if err != nil {
		return err
	}
	defer database.Close()

	cfg, err := db.GetConfig(database)
	if err != nil {
		return errNotSetUp
	}

	pw, err := readPassword("New password for " + cfg.AdminUsername + ": ")
	if err != nil {
		return err
	}
	if len(pw) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		again, err := readPassword("Again: ")
		if err != nil {
			return err
		}
		if again != pw {
			return fmt.Errorf("passwords do not match")
		}
	}

	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := db.UpdatePassword(database, hash); err != nil {
		return err
	}
	fmt.Println("Password updated. Log in as", cfg.AdminUsername)
	return nil
}

// readPassword reads without echo from a terminal, or one line from a
// pipe so scripts can do: echo "$PW" | flightdeck reset-password
func readPassword(prompt string) (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Print(prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		return string(b), err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("no password on stdin")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func openDB(dataDir string) (*sql.DB, error) {
	path := filepath.Join(dataDir, "flightdeck.db")
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("permission denied reading %s; run with sudo", path)
		}
		return nil, fmt.Errorf("no flightdeck database at %s (set FLIGHTDECK_DATA_DIR if it lives elsewhere)", path)
	}
	return db.Open(path)
}
