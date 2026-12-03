package main

import (
	"context"
	"crypto/rand"
	"docsync/internal/chromesetup"
	"docsync/internal/core"
	"docsync/internal/dashboard"
	"docsync/internal/ipc"
	"docsync/internal/platform"
	"docsync/internal/protocol"
	"docsync/internal/tray"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "DocSync:", err)
		os.Exit(1)
	}
}
func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	bin := filepath.Dir(exe)
	desktop := strings.EqualFold(filepath.Base(exe), "DocSync Desktop.exe")
	defaultHome := "runtime"
	if desktop {
		defaultHome = filepath.Join(bin, "runtime")
	}
	homeFlag := flag.String("home", defaultHome, "dedicated local runtime directory")
	configPath := flag.String("config", "", "optional YAML file with public documentation collections")
	headless := flag.Bool("headless", false, "run without a system tray")
	printURL := flag.Bool("print-dashboard-url", false, "print the local authenticated dashboard URL and exit")
	flag.Parse()
	home, err := filepath.Abs(*homeFlag)
	if err != nil {
		return err
	}
	if home == filepath.VolumeName(home)+string(filepath.Separator) {
		return errors.New("home must be a dedicated directory, not a volume root")
	}
	if *printURL {
		token, err := os.ReadFile(filepath.Join(home, "data", "dashboard-token"))
		if err != nil {
			return err
		}
		address, err := os.ReadFile(filepath.Join(home, "data", "dashboard-address"))
		if err != nil {
			return err
		}
		fmt.Println(dashboard.LoginURL(strings.TrimSpace(string(address)), strings.TrimSpace(string(token))))
		return nil
	}
	cfg := core.DesktopConfig()
	if *configPath != "" {
		cfg, err = core.LoadConfig(*configPath)
		if err != nil {
			return err
		}
	}
	if err = cfg.Validate(); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(cfg.DashboardAddress)
	if err != nil || host != "127.0.0.1" {
		return errors.New("dashboard_address must use 127.0.0.1")
	}
	if err = platform.PrivateHome(home); err != nil {
		return fmt.Errorf("private runtime directory: %w", err)
	}
	// Own IPC before opening/recovering database leases. A second process must
	// never mutate the first process's active queue.
	local, err := ipc.Listen(home)
	if err != nil {
		return fmt.Errorf("another instance owns this runtime or IPC is unavailable: %w", err)
	}
	defer local.Close()
	engine, err := core.Open(home, cfg)
	if err != nil {
		return err
	}
	defer engine.Close()
	logDir := filepath.Join(home, "logs")
	if err = os.MkdirAll(logDir, 0700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(logDir, "docsync.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	logger := slog.New(slog.NewJSONHandler(io.MultiWriter(os.Stderr, logFile), nil))
	token, err := localToken(filepath.Join(home, "data", "dashboard-token"))
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", cfg.DashboardAddress)
	if err != nil {
		return fmt.Errorf("dashboard listen: %w", err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	handler, err := dashboard.NewDesktop(engine, address, token, chromesetup.New(bin, home))
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(home, "data", "dashboard-address"), []byte(address+"\n"), 0600); err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		err := ipc.Serve(ctx, local, func(c context.Context, r protocol.Request) protocol.Response {
			response := engine.Handle(c, r)
			if r.Type == "result" || response.Type == "job" {
				logger.Info("acquisition", "request_type", r.Type, "job_id", r.JobID, "response", response.Type)
			}
			return response
		})
		if err != nil {
			logger.Error("IPC stopped", "error", err)
			cancel()
		}
	}()
	go func() {
		defer wg.Done()
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("dashboard stopped", "error", err)
			cancel()
		}
	}()
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			if err := engine.Tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
				logger.Error("scheduler tick", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	// Shutdown runs independently because a native tray owns the main thread.
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = server.Shutdown(shutdownCtx)
		_ = local.Close()
		wg.Wait()
		close(done)
	}()
	logger.Info("started", "dashboard", "http://"+address, "home", home, "headless", *headless)
	report := func(err error) {
		if err != nil {
			logger.Error("tray operation", "error", err)
		}
	}
	if *headless {
		<-ctx.Done()
	} else {
		if desktop {
			report(tray.Open(dashboard.LoginURL(address, token)))
		}
		tray.Run(ctx, tray.Actions{
			Dashboard:  func() error { return tray.Open(dashboard.LoginURL(address, token)) },
			Repository: func() error { return tray.Open(filepath.Join(home, "library")) },
			Logs:       func() error { return tray.Open(logDir) },
			Sync:       func() error { return engine.Sync(ctx, "") }, Pause: func(paused bool) error { return engine.Pause(ctx, paused) },
			Status: func() (tray.Status, error) {
				s, err := engine.Snapshot(ctx)
				return tray.Status{Paused: s.Paused, BrowserConnected: s.BrowserConnected, Pending: s.Counts.Pending}, err
			},
			Quit: cancel, Report: report,
		})
	}
	cancel()
	<-done
	logger.Info("stopped")
	return nil
}

func localToken(path string) (string, error) {
	if data, err := os.ReadFile(path); err == nil {
		token := strings.TrimSpace(string(data))
		decoded, err := hex.DecodeString(token)
		if err != nil || len(decoded) != 32 {
			return "", errors.New("invalid dashboard token file")
		}
		return token, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(bytes[:])
	return token, os.WriteFile(path, []byte(token+"\n"), 0600)
}
