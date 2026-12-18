package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/api"
	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db"
	"github.com/joho/godotenv"
)

func main() {
	// loads repo-root .env when you run from backend/core or repo root
	_ = godotenv.Load()
	_ = godotenv.Load("../../.env")
	api.LoadTimings() // after .env — not in init()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	evalCtx, evalCancel := context.WithCancel(context.Background())
	defer evalCancel()
	go api.StartAlertEvaluator(evalCtx, pool)

	port := os.Getenv("PORT")
	host := os.Getenv("HOST")
	address := host+port

	// One port for REST (HTTP/1.1) and gRPC (HTTP/2 without TLS, "h2c").
	// No WriteTimeout: an agent's gRPC stream stays open for hours. HTTP/2
	// pings notice a dead agent instead (no answer within 15 s → closed).
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{
		Addr:              address,
		Handler:           api.NewRouter(pool),
		ReadHeaderTimeout: 10 * time.Second,
		Protocols:         &protocols,
		HTTP2: &http.HTTP2Config{
			SendPingTimeout: 20 * time.Second,
			PingTimeout:     15 * time.Second,
		},
	}

	log.Printf("listening on %s", address)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}