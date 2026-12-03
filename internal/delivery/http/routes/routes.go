package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"ticket-booking-system/internal/delivery/http/handlers"
)

// Deps holds everything the routes need. Future modules add fields here.
type Deps struct {
	Auth           *handlers.AuthHandler
	Organizer      *handlers.OrganizerHandler
	Event          *handlers.EventHandler
	Booking        *handlers.BookingHandler
	Payment        *handlers.PaymentHandler
	Ticket         *handlers.TicketHandler
	Staff          *handlers.StaffHandler
	POS            *handlers.POSHandler
	Checkin        *handlers.CheckinHandler
	Finance        *handlers.FinanceHandler
	Dashboard      *handlers.DashboardHandler
	AuthMiddleware gin.HandlerFunc
}

func Setup(router *gin.Engine, db *gorm.DB, deps Deps) {
	router.GET("/health", func(c *gin.Context) {
		sqlDB, err := db.DB()
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status": "unhealthy",
				"error":  "database connection unavailable",
			})
			return
		}

		if err := sqlDB.PingContext(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status": "unhealthy",
				"error":  "database ping failed",
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status":   "healthy",
			"database": "connected",
		})
	})
	router.StaticFile("/docs/openapi.yaml", "./docs/openapi.yaml")
	router.GET("/docs", func(c *gin.Context) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusOK, swaggerPage)
	})

	v1 := router.Group("/api/v1")
	registerAuthRoutes(v1, deps.Auth, deps.AuthMiddleware)

	if deps.Organizer != nil {
		registerOrganizerRoutes(v1, deps.Organizer, deps.AuthMiddleware)
	}
	if deps.Event != nil {
		registerEventRoutes(v1, deps.Event, deps.AuthMiddleware)
	}
	if deps.Booking != nil {
		registerBookingRoutes(v1, deps.Booking, deps.AuthMiddleware)
	}
	if deps.Payment != nil {
		registerPaymentRoutes(v1, deps.Payment, deps.AuthMiddleware)
	}
	if deps.Ticket != nil {
		registerTicketRoutes(v1, deps.Ticket, deps.AuthMiddleware)
	}
	if deps.Staff != nil {
		registerStaffRoutes(v1, deps.Staff, deps.AuthMiddleware)
	}
	if deps.POS != nil {
		registerPOSRoutes(v1, deps.POS, deps.AuthMiddleware)
	}
	if deps.Checkin != nil {
		registerCheckinRoutes(v1, deps.Checkin, deps.AuthMiddleware)
	}
	if deps.Finance != nil {
		registerFinanceRoutes(v1, deps.Finance, deps.AuthMiddleware)
	}
	if deps.Dashboard != nil {
		registerDashboardRoutes(v1, deps.Dashboard, deps.AuthMiddleware)
	}
}

const swaggerPage = `<!DOCTYPE html>
<html>
<head>
  <title>Brothers IT PLC API</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    SwaggerUIBundle({ url: "/docs/openapi.yaml", dom_id: "#swagger-ui" });
  </script>
</body>
</html>`
