package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"virungapay-be/internal/config"
	"virungapay-be/internal/database"
	"virungapay-be/internal/seed"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	db, err := database.New(cfg.Database)
	if err != nil {
		fmt.Fprintf(os.Stderr, "database: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	result, err := seed.Demo(ctx, db.DB())
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("Demo seed ready (idempotent).")
	fmt.Println()
	fmt.Println("Guides (mobile email code):")
	for _, g := range result.Guides {
		fmt.Printf("  %s  (%s)\n", g.Email, g.Name)
	}
	fmt.Println()
	fmt.Printf("Operator (web password):  %s  /  password1\n", result.OperatorEmail)
	fmt.Printf("Tourist (mobile email code):  %s  (wallet funded)\n", result.TouristEmail)
	fmt.Printf("Trips ensured: %d · Experiences touched: %d · New slots: %d\n", result.Trips, result.Experiences, result.Slots)
}
