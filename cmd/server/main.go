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

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func main() {
	port := flag.Int("port", 8080, "HTTP listen port")
	dataDir := flag.String("data", defaultDataDir(), "Data directory for SQLite DB and uploads")
	noBrowser := flag.Bool("no-browser", false, "Do not open the browser automatically on startup")
	flag.Parse()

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

	localURL := fmt.Sprintf("http://127.0.0.1:%d", *port)
	fmt.Println("====================================================")
	fmt.Printf("  Cafe Orders Server v%s\n", server.AppVersion)
	fmt.Printf("  Data folder : %s\n", store.DataDir)
	fmt.Printf("  Local URL   : %s\n", localURL)
	fmt.Printf("  LAN URL     : %s\n", srv.LanURL)
	fmt.Printf("  Waiter      : %s/waiter\n", srv.LanURL)
	fmt.Printf("  Kitchen     : %s/kitchen\n", srv.LanURL)
	fmt.Printf("  Admin       : %s/admin\n", srv.LanURL)
	fmt.Println("====================================================")
	fmt.Println("Keep this window open while using the cafe system.")
	fmt.Println("Press Ctrl+C to stop safely.")

	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	if !*noBrowser {
		go func() {
			time.Sleep(450 * time.Millisecond)
			openBrowser(localURL)
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nShutting down cleanly...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
