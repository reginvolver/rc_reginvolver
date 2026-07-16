package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"rc_reginvolver/api"
	"rc_reginvolver/db"
	"rc_reginvolver/worker"
)

func main() {
	log.Println("Starting RegInvolver notification gateway...")

	// 1. Load config from env
	connStr := os.Getenv("DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://postgres:postgres@localhost:5432/reginvolver?sslmode=disable"
	}
	apiKey := os.Getenv("REGINVOLVER_API_KEY")
	if apiKey == "" {
		apiKey = "default-secret-key"
		log.Printf("WARNING: REGINVOLVER_API_KEY is not set. Defaulting to '%s'", apiKey)
		os.Setenv("REGINVOLVER_API_KEY", apiKey)
	}

	// 2. Init database
	database, err := db.InitDB(connStr)
	if err != nil {
		log.Fatalf("Fatal: failed to connect to database: %v", err)
	}
	defer database.Close()
	log.Println("Database connection established.")

	// 3. Start background Engine
	// Configure: maxPool = 10, QPS = 50.0, burst = 50
	engine := worker.NewEngine(database, 10, 50.0, 50)
	engine.Start()
	log.Println("Background worker engine started.")

	// 4. Start HTTP Server
	server := api.NewServer(database)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	srv := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
	}

	go func() {
		log.Printf("HTTP Server is listening on port %s...", port)
		log.Printf("Access dashboard at http://localhost:%s/dashboard/", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP Server ListenAndServe failed: %v", err)
		}
	}()

	// 5. Graceful shutdown
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("HTTP Server forced to shutdown: %v", err)
	}

	engine.Stop()
	log.Println("RegInvolver stopped.")
}
