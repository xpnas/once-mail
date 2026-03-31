package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"once-mail/internal/config"
	"once-mail/internal/handler"
	"once-mail/internal/hub"
	"once-mail/internal/smtpd"
)

func main() {
	configPath := flag.String("config", "config.json", "Path to config file")
	flag.Parse()

	cfg := config.Load(*configPath)
	log.Printf("Domain: %s | SMTP: %s:%d | HTTP: :%d",
		cfg.Domain, cfg.SMTPHost, cfg.SMTPPort, cfg.HTTPPort)

	h := hub.New(&cfg)

	// Start SMTP server
	if err := smtpd.Start(&cfg, h); err != nil {
		log.Fatalf("Failed to start SMTP server: %v", err)
	}

	// Start HTTP server
	mux := handler.Setup(h, cfg.PublicDir)
	addr := fmt.Sprintf(":%d", cfg.HTTPPort)
	srv := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// Graceful shutdown
	go func() {
		log.Printf("HTTP server listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	log.Printf("Received %v, shutting down...", sig)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}
	log.Println("Server exited")
}
