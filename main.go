package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"golang.ngrok.com/ngrok"
	ngrokconfig "golang.ngrok.com/ngrok/config"
)

func main() {
	cfgPath := "config.json"
	if len(os.Args) > 1 {
		cfgPath = os.Args[1]
	}

	cfg, err := loadConfig(cfgPath)
	if err != nil {
		log.Fatalf("Config: %v", err)
	}

	db, err := initDB(cfg.DBPath)
	if err != nil {
		log.Fatalf("DB: %v", err)
	}
	defer db.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cw := NewChatwootClient(cfg)
	bridge := NewTelegramBridge(cfg, db, cw)

	// Start Telegram in background
	tgErr := make(chan error, 1)
	go func() {
		tgErr <- bridge.Run(ctx)
	}()

	// Setup HTTP mux
	mux := http.NewServeMux()
	mux.HandleFunc("/chatwoot-webhook", webhookHandler(bridge))

	// Start server (ngrok or plain)
	srvErr := make(chan error, 1)
	if cfg.Ngrok.Authtoken != "" {
		go func() {
			tun, err := ngrok.Listen(ctx,
				ngrokconfig.HTTPEndpoint(),
				ngrok.WithAuthtoken(cfg.Ngrok.Authtoken),
			)
			if err != nil {
				srvErr <- fmt.Errorf("ngrok: %w", err)
				return
			}
			fmt.Printf("\n╔══════════════════════════════════════════════════╗\n")
			fmt.Printf("║  Webhook URL:                                    ║\n")
			fmt.Printf("║  %s/chatwoot-webhook\n", tun.URL())
			fmt.Printf("╚══════════════════════════════════════════════════╝\n\n")
			srvErr <- http.Serve(tun, mux)
		}()
	} else {
		addr := "0.0.0.0:" + cfg.Port
		log.Printf("Webhook server on http://%s/chatwoot-webhook", addr)
		go func() {
			srvErr <- http.ListenAndServe(addr, mux)
		}()
	}

	select {
	case err := <-tgErr:
		if err != nil {
			log.Fatalf("Telegram: %v", err)
		}
	case err := <-srvErr:
		if err != nil {
			log.Fatalf("Server: %v", err)
		}
	case <-ctx.Done():
		log.Println("Shutting down...")
	}
}
