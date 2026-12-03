package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ticket-booking-system/internal/application/auth"
	bookingapp "ticket-booking-system/internal/application/booking"
	checkinapp "ticket-booking-system/internal/application/checkin"
	dashboardapp "ticket-booking-system/internal/application/dashboard"
	eventapp "ticket-booking-system/internal/application/event"
	financeapp "ticket-booking-system/internal/application/finance"
	orgapp "ticket-booking-system/internal/application/organizer"
	paymentapp "ticket-booking-system/internal/application/payment"
	posapp "ticket-booking-system/internal/application/pos"
	staffapp "ticket-booking-system/internal/application/staff"
	ticketapp "ticket-booking-system/internal/application/ticket"
	"ticket-booking-system/internal/config"
	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/routes"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/internal/infrastructure/security"
	"ticket-booking-system/internal/infrastructure/services"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	db, err := postgres.Connect(cfg)
	if err != nil {
		log.Fatalf("Database connection error: %v", err)
	}

	log.Println("Connected to PostgreSQL successfully")

	if err := postgres.Migrate(db); err != nil {
		log.Fatalf("Database migration error: %v", err)
	}

	log.Println("Database migrations completed successfully")

	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	// ----- dependency wiring -----
	jwtService, err := security.NewJWTService(cfg.JWTSecret, cfg.JWTIssuer, cfg.AccessTokenTTL)
	if err != nil {
		log.Fatalf("JWT setup error: %v", err)
	}

	authService := auth.NewService(
		repositories.NewUserRepository(db),
		repositories.NewRefreshTokenRepository(db),
		security.NewPasswordHasher(),
		jwtService,
		services.NewTokenGenerator(),
		postgres.NewTxManager(db),
		cfg.RefreshTokenTTL,
	)

	orgService := orgapp.NewService(
		repositories.NewOrganizerRepository(db),
		postgres.NewTxManager(db),
	)
	eventService := eventapp.NewService(
		repositories.NewEventRepository(db),
		repositories.NewTicketTypeRepository(db),
		repositories.NewOrganizerRepository(db),
		postgres.NewTxManager(db),
	)

	userRepo := repositories.NewUserRepository(db)
	bookingService := bookingapp.NewService(
		repositories.NewBookingRepository(db),
		repositories.NewInventoryRepository(db),
		repositories.NewEventRepository(db),
		userRepo,
		repositories.NewOrganizerRepository(db),
		postgres.NewTxManager(db),
	)

	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	go bookingapp.RunExpiryWorker(workerCtx, bookingService, 30*time.Second, slog.Default())

	accountCipher, err := security.NewAccountCipher(cfg.PayoutEncryptionKey)
	if err != nil {
		log.Fatalf("PAYOUT_ENCRYPTION_KEY error: %v", err)
	}
	financeRepo := repositories.NewFinanceRepository(db)
	financeService := financeapp.NewService(
		financeRepo, financeRepo, financeRepo,
		repositories.NewEventRepository(db),
		repositories.NewOrganizerRepository(db),
		accountCipher, postgres.NewTxManager(db),
	)

	ticketRepo := repositories.NewTicketRepository(db)
	qr := services.NewQRGenerator(cfg.JWTSecret)
	paymentService := paymentapp.NewService(
		repositories.NewPaymentRepository(db),
		repositories.NewBookingRepository(db),
		repositories.NewInventoryRepository(db),
		ticketRepo, qr, postgres.NewTxManager(db), financeService,
	)
	ticketService := ticketapp.NewService(ticketRepo, repositories.NewOrganizerRepository(db), qr)

	staffService := staffapp.NewService(
		repositories.NewStaffRepository(db),
		userRepo,
		repositories.NewOrganizerRepository(db),
		repositories.NewEventRepository(db),
		security.NewPasswordHasher(),
		postgres.NewTxManager(db),
	)

	posService := posapp.NewService(
		repositories.NewBookingRepository(db),
		repositories.NewInventoryRepository(db),
		repositories.NewPaymentRepository(db),
		ticketRepo,
		repositories.NewStaffRepository(db),
		repositories.NewEventRepository(db),
		repositories.NewOrganizerRepository(db),
		qr,
		postgres.NewTxManager(db),
		financeService,
	)

	checkinService := checkinapp.NewService(
		repositories.NewCheckinRepository(db),
		repositories.NewStaffRepository(db),
		repositories.NewEventRepository(db),
		repositories.NewOrganizerRepository(db),
		qr,
		postgres.NewTxManager(db),
	)

	dashboardService := dashboardapp.NewService(
		repositories.NewDashboardRepository(db),
		financeRepo,
		repositories.NewOrganizerRepository(db),
		repositories.NewStaffRepository(db),
	)

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())

	routes.Setup(router, db, routes.Deps{
		Finance:        handlers.NewFinanceHandler(financeService),
		Auth:           handlers.NewAuthHandler(authService),
		Organizer:      handlers.NewOrganizerHandler(orgService),
		Event:          handlers.NewEventHandler(eventService),
		Booking:        handlers.NewBookingHandler(bookingService),
		Payment:        handlers.NewPaymentHandler(paymentService),
		Ticket:         handlers.NewTicketHandler(ticketService),
		Staff:          handlers.NewStaffHandler(staffService),
		POS:            handlers.NewPOSHandler(posService),
		Checkin:        handlers.NewCheckinHandler(checkinService),
		Dashboard:      handlers.NewDashboardHandler(dashboardService),
		AuthMiddleware: middleware.Authenticate(jwtService),
	})

	server := &http.Server{
		Addr:              ":" + cfg.AppPort,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("Server running on port %s", cfg.AppPort)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")

	sqlDB, err := db.DB()
	if err == nil {
		defer sqlDB.Close()
	}

	log.Println("Server stopped")
}
