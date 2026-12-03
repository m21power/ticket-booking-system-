package main

import (
	"context"
	"errors"
	"log"
	"os"
	"regexp"

	"ticket-booking-system/internal/config"
	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/internal/infrastructure/security"
)

// Usage: ADMIN_PHONE=+251911000000 ADMIN_PASSWORD='...' go run ./cmd/seed
func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	phone := os.Getenv("ADMIN_PHONE")
	password := os.Getenv("ADMIN_PASSWORD")
	name := os.Getenv("ADMIN_NAME")
	if name == "" {
		name = "System Admin"
	}
	if !regexp.MustCompile(`^\+?[0-9]{9,15}$`).MatchString(phone) {
		log.Fatal("ADMIN_PHONE is required (9-15 digits, optionally starting with +)")
	}
	if len(password) < 8 || len(password) > 72 {
		log.Fatal("ADMIN_PASSWORD is required (8-72 characters)")
	}

	db, err := postgres.Connect(cfg)
	if err != nil {
		log.Fatalf("Database connection error: %v", err)
	}
	users := repositories.NewUserRepository(db)
	ctx := context.Background()

	_, err = users.GetByPhone(ctx, phone)
	if err == nil {
		log.Println("Admin already exists, nothing to do")
		return
	}
	if !errors.Is(err, user.ErrNotFound) {
		log.Fatalf("Lookup error: %v", err)
	}

	hash, err := security.NewPasswordHasher().Hash(password)
	if err != nil {
		log.Fatalf("Hash error: %v", err)
	}
	admin := &user.User{
		FullName: name, Phone: &phone, PasswordHash: hash,
		Role: user.RoleAdmin, Active: true,
	}
	if err := users.Create(ctx, admin); err != nil {
		log.Fatalf("Could not create admin: %v", err)
	}
	log.Printf("Admin created: %s", phone)
}
