package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"cafe-orders/internal/db"
	"cafe-orders/internal/server"
	"cafe-orders/web"
)

func defaultDataDir() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "CafeOrders")
	}
	return filepath.Join(".", "data")
}

// isAlreadyRunning checks if a local Cafe Orders instance is already listening on the port.
func isAlreadyRunning(localURL string) bool {
	client := &http.Client{Timeout: 900 * time.Millisecond}
	resp, err := client.Get(localURL + "/api/health")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// openAppWindow launches a sleek standalone browser app window (no address bar) on Windows
// using Edge or Chrome when available, falling back to the default system browser.
func openAppWindow(url string) {
	if runtime.GOOS == "windows" {
		candidates := []string{
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
		}
		for _, exe := range candidates {
			if exe != "" {
				if _, err := os.Stat(exe); err == nil {
					cmd := exec.Command(exe, "--app="+url, "--window-size=1180,780")
					if err := cmd.Start(); err == nil {
						return
					}
				}
			}
		}
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
		return
	}
	if runtime.GOOS == "darwin" {
		_ = exec.Command("open", url).Start()
		return
	}
	_ = exec.Command("xdg-open", url).Start()
}

func main() {
	port := flag.Int("port", 8080, "HTTP listen port")
	dataDir := flag.String("data", defaultDataDir(), "Data directory for SQLite DB and uploads")
	noBrowser := flag.Bool("no-browser", false, "Do not open the browser automatically on startup")
	flag.Parse()

	localURL := fmt.Sprintf("http://127.0.0.1:%d", *port)
	if isAlreadyRunning(localURL) {
		if !*noBrowser {
			openAppWindow(localURL)
		}
		return
	}

	store, err := db.Open(*dataDir)
	if err != nil {
		log.Fatalf("Failed to open database at %s: %v", *dataDir, err)
	}
	defer func() { _ = store.Close() }()

	srv := server.New(store, web.Assets, *port)
	addr := fmt.Sprintf("0.0.0.0:%d", *port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	stopCh := make(chan struct{}, 1)
	srv.OnShutdown = func() {
		select {
		case stopCh <- struct{}{}:
		default:
		}
	}

	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	if !*noBrowser {
		go func() {
			time.Sleep(400 * time.Millisecond)
			openAppWindow(localURL)
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case <-sigCh:
	case <-stopCh:
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
