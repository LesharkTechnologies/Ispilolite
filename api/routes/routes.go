package routes

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"ispilolite/api/handlers"
	"ispilolite/internal/i18n"
	"ispilolite/internal/middleware"
	"ispilolite/internal/repository/postgres"
	"ispilolite/internal/search"
	availabilitysvc "ispilolite/internal/services/availability"
	chatsvc "ispilolite/internal/services/chat"
	coveragemapsvc "ispilolite/internal/services/coveragemap"
	disputesvc "ispilolite/internal/services/dispute"
	earningssvc "ispilolite/internal/services/earnings"
	"ispilolite/internal/services/geospatial"
	"ispilolite/internal/services/jobrequest"
	"ispilolite/internal/services/matching"
	"ispilolite/internal/services/notification"
	paymentsvc "ispilolite/internal/services/payment"
	realtimesvc "ispilolite/internal/services/realtime"
	referralsvc "ispilolite/internal/services/referral"
	warrantysvc "ispilolite/internal/services/warranty"
	"ispilolite/pkg/database"
	"ispilolite/pkg/idempotency"
	"ispilolite/pkg/monitoring"
	appnotifications "ispilolite/pkg/notifications"
	"ispilolite/pkg/profilelink"
)

// SetupRouter builds the application's Gin router. Business handlers still use
// net/http signatures so they can be migrated independently; stdHandler and
// authHandler provide the compatibility boundary during that transition.
//
// It fails fast when a dependency is unavailable so a misconfigured deployment
// reports a clear error instead of panicking on a later nil dereference. The
// returned matcher is the same instance used by the routes, so entrypoints can
// start its expiry worker.
func SetupRouter() (http.Handler, *matching.MatchingService, error) {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	accountRepo, err := postgres.NewUserRepo()
	if err != nil {
		return nil, nil, err
	}
	middleware.SetAccountActiveChecker(accountRepo.AccountActive)

	authHandlerInst, err := handlers.NewAuthHandler()
	if err != nil {
		return nil, nil, err
	}
	isp, err := handlers.NewISPHandler()
	if err != nil {
		return nil, nil, err
	}
	client, err := handlers.NewClientHandler()
	if err != nil {
		return nil, nil, err
	}
	profileLinks, err := profilelink.FromEnv()
	if err != nil {
		return nil, nil, err
	}
	followHandler, err := handlers.NewFollowHandler(profileLinks)
	if err != nil {
		return nil, nil, err
	}
	profileHandler, err := handlers.NewPublicProfileHandler(profileLinks)
	if err != nil {
		return nil, nil, err
	}
	publicDiscovery, err := handlers.NewPublicDiscoveryHandler(profileLinks)
	if err != nil {
		return nil, nil, err
	}
	socialHandler, err := handlers.NewSocialHandler()
	if err != nil {
		return nil, nil, err
	}
	ispEndpoints, err := handlers.NewISPEndpointsHandler()
	if err != nil {
		return nil, nil, err
	}
	technician, err := handlers.NewTechnicianHandler()
	if err != nil {
		return nil, nil, err
	}
	admin, err := handlers.NewAdminHandler()
	if err != nil {
		return nil, nil, err
	}
	supportReports, err := handlers.NewSupportReportHandler()
	if err != nil {
		return nil, nil, err
	}
	appContent, err := handlers.NewAppContentHandler()
	if err != nil {
		return nil, nil, err
	}
	location, err := handlers.NewLocationHandler()
	if err != nil {
		return nil, nil, err
	}
	quotation, err := handlers.NewQuotationHandler()
	if err != nil {
		return nil, nil, err
	}
	reviewAdmin, err := handlers.NewReviewAdminHandler()
	if err != nil {
		return nil, nil, err
	}
	smsAdmin, err := handlers.NewSMSAdminHandler()
	if err != nil {
		return nil, nil, err
	}
	notificationsHandler, err := handlers.NewNotificationHandler()
	if err != nil {
		return nil, nil, err
	}
	criticalAlerts, err := handlers.NewCriticalAlertHandler()
	if err != nil {
		return nil, nil, err
	}
	vacancies, err := handlers.NewVacancyHandler()
	if err != nil {
		return nil, nil, err
	}
	billing, err := handlers.NewBillingHandler()
	if err != nil {
		return nil, nil, err
	}
	promotion, err := handlers.NewPromotionHandler()
	if err != nil {
		return nil, nil, err
	}
	showcase, err := handlers.NewShowcaseHandler()
	if err != nil {
		return nil, nil, err
	}
	installationOperations, err := handlers.NewInstallationOperationsHandler()
	if err != nil {
		return nil, nil, err
	}
	mediaHandler := handlers.NewMediaHandler()
	speedTestHandler, err := handlers.NewSpeedTestHandler()
	if err != nil {
		return nil, nil, err
	}
	geoRepo, err := postgres.NewGeospatialRepository()
	if err != nil {
		return nil, nil, err
	}
	geoHandler := handlers.NewGeospatialHandler(geospatial.NewGeospatialService(geoRepo))
	matchingRepo, err := postgres.NewMatchingRepository()
	if err != nil {
		return nil, nil, err
	}
	notificationRepo, err := postgres.NewNotificationRepositoryAdapter()
	if err != nil {
		return nil, nil, err
	}
	notificationService := appnotifications.NewService(notificationRepo, notification.NewSenderFromEnv())
	matcher := matching.NewMatchingService(matchingRepo, notificationService)
	matchingHandler := handlers.NewMatchingHandler(matcher)
	jobrequest.SetMatcher(matcher)
	realtimeRepo, err := postgres.NewRealtimeRepository()
	if err != nil {
		return nil, nil, err
	}
	realtimeService := realtimesvc.NewService(realtimeRepo, database.GetRedis(), notificationService, appnotifications.Default)
	realtimeHandler := handlers.NewRealtimeHandler(realtimeService)
	jobrequest.SetEventPublisher(realtimeService)
	chatRepo, err := postgres.NewChatRepository()
	if err != nil {
		return nil, nil, err
	}
	chatHandler := handlers.NewChatHandler(chatsvc.NewService(chatRepo, notificationService, appnotifications.Default))
	availabilityRepo, err := postgres.NewAvailabilityRepository()
	if err != nil {
		return nil, nil, err
	}
	availabilityHandler := handlers.NewAvailabilityHandler(availabilitysvc.NewService(availabilityRepo))
	paymentRepo, err := postgres.NewPaymentRepository()
	if err != nil {
		return nil, nil, err
	}
	paymentHandler := handlers.NewPaymentHandler(paymentsvc.NewService(paymentRepo, paymentsvc.ProvidersFromEnv(), notificationService))
	warrantyRepo, err := postgres.NewWarrantyRepository()
	if err != nil {
		return nil, nil, err
	}
	warrantyHandler := handlers.NewWarrantyHandler(warrantysvc.NewService(warrantyRepo))
	coverageMapRepo, err := postgres.NewCoverageMapRepository()
	if err != nil {
		return nil, nil, err
	}
	coverageMapHandler := handlers.NewCoverageMapHandler(coveragemapsvc.NewService(coverageMapRepo))
	referralRepo, err := postgres.NewReferralRepository()
	if err != nil {
		return nil, nil, err
	}
	referralHandler := handlers.NewReferralHandler(referralsvc.NewService(referralRepo))
	disputeRepo, err := postgres.NewDisputeRepository()
	if err != nil {
		return nil, nil, err
	}
	disputeHandler := handlers.NewDisputeHandler(disputesvc.NewService(disputeRepo))
	customerFlagHandler, err := handlers.NewCustomerFlagHandler()
	if err != nil {
		return nil, nil, err
	}
	identityHandler, err := handlers.NewIdentityVerificationHandler()
	if err != nil {
		return nil, nil, err
	}
	cardsHandler, err := handlers.NewCardsHandler()
	if err != nil {
		return nil, nil, err
	}
	jobRequestRepo, err := postgres.NewJobRequestRepo()
	if err != nil {
		return nil, nil, err
	}
	jobPairingHandler, err := handlers.NewJobPairingHandler(jobRequestRepo, paymentRepo, notificationService)
	if err != nil {
		return nil, nil, err
	}
	earningsRepo, err := postgres.NewEarningsRepository()
	if err != nil {
		return nil, nil, err
	}
	earningsHandler := handlers.NewEarningsHandler(earningssvc.NewService(earningsRepo))

	// --- Search service: Elasticsearch fast path + Postgres fallback -------
	// Wire Elasticsearch when ES_ADDRESSES is set; otherwise search runs
	// Postgres-only (graceful degradation). The same DB reader powers the
	// fallback so no new connection pool is needed.
	var esRepo search.Repository
	var esClient *search.Client
	if esAddrs := os.Getenv("ES_ADDRESSES"); envBool("ES_ENABLED", true) && esAddrs != "" {
		cfg := search.Config{
			Addresses:   splitAddrsEnv(esAddrs),
			Username:    os.Getenv("ES_USERNAME"),
			Password:    os.Getenv("ES_PASSWORD"),
			APIKey:      os.Getenv("ES_API_KEY"),
			EnableSniff: envBool("ES_ENABLE_SNIFF", false),
		}
		c, err := search.NewClient(cfg)
		if err != nil {
			log.Printf("WARN search: elasticsearch client failed, running postgres-only: %v", err)
		} else {
			esClient = c
			esRepo = search.NewESRepository(esClient)
			// Probe + ensure indices (non-fatal).
			bootCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if perr := esClient.Ping(bootCtx); perr != nil {
				log.Printf("WARN search: elasticsearch unreachable at startup, running postgres-only: %v", perr)
			} else {
				log.Printf("search: elasticsearch reachable")
				if envBool("ES_ENSURE_INDICES", true) {
					if err := esClient.EnsureIndices(bootCtx); err != nil {
						log.Printf("WARN search: could not ensure indices: %v", err)
					}
				}
			}
			cancel()
		}
	}

	pgRepo := search.NewPostgresRepository(database.GetReader())
	searchConfig := search.DefaultServiceConfig()
	searchConfig.ESTimeout = envDuration("ES_REQUEST_TIMEOUT", searchConfig.ESTimeout)
	searchConfig.FallbackTimeout = envDuration("ES_FALLBACK_TIMEOUT", searchConfig.FallbackTimeout)
	searchConfig.Breaker.Threshold = envInt("ES_BREAKER_THRESHOLD", searchConfig.Breaker.Threshold)
	searchConfig.Breaker.Cooldown = envDuration("ES_BREAKER_COOLDOWN", searchConfig.Breaker.Cooldown)
	searchConfig.Strategy = getenv("ES_FALLBACK_STRATEGY", search.StrategyESFirst)
	svc := search.NewService(esRepo, pgRepo, searchConfig, log.Default())
	if esClient != nil {
		svc.WithHealthChecker(search.NewHealthChecker(esClient.ES()))
		search.SetDefaultSyncer(search.NewSyncer(database.GetReader(), esClient, log.Default()))
	} else {
		svc.WithHealthChecker(search.NewHealthChecker(nil))
	}
	searchHandler := handlers.NewSearchHandler(svc)

	// Search routes are registered below after the /api/v1 group is defined.

	// CORS: restrict to configured origins in production. Empty = disabled.
	corsOrigins := strings.Split(getenv("CORS_ALLOWED_ORIGINS", ""), ",")
	for i, o := range corsOrigins {
		corsOrigins[i] = strings.TrimSpace(o)
	}

	// Separate rate limiters: auth endpoints are much stricter.
	authLimiter := middleware.NewRateLimiter(database.GetRedis(), 5, time.Minute)    // 5/min for register/OTP
	loginLimiter := middleware.NewRateLimiter(database.GetRedis(), 8, 5*time.Minute) // 8 attempts per 5 mins for login
	apiLimiter := middleware.NewRateLimiter(database.GetRedis(), 300, time.Minute)   // 300/min for standard API

	router.Use(stdMiddleware(middleware.SecurityHeaders()))
	router.Use(stdMiddleware(middleware.StrictTransportSecurity(24 * time.Hour)))
	router.Use(stdMiddleware(middleware.CORS(corsOrigins)))
	router.Use(stdMiddleware(i18n.Middleware()))

	// Public health/metrics are not rate-limited.
	router.GET("/health", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	router.GET("/readyz", readiness)
	router.GET("/.well-known/assetlinks.json", func(c *gin.Context) {
		pkg := getenv("ANDROID_APP_PACKAGE", "ke.co.ispilo.lite")
		raw := strings.TrimSpace(os.Getenv("ANDROID_APP_LINK_SHA256"))
		if raw == "" {
			c.JSON(http.StatusOK, []any{})
			return
		}
		var fps []string
		for _, p := range strings.Split(raw, ",") {
			if s := strings.TrimSpace(p); s != "" {
				fps = append(fps, s)
			}
		}
		c.JSON(http.StatusOK, []gin.H{{
			"relation": []string{"delegate_permission/common.handle_all_urls"},
			"target": gin.H{
				"namespace":                "android_app",
				"package_name":             pkg,
				"sha256_cert_fingerprints": fps,
			},
		}})
	})
	// /metrics is private: guarded by METRICS_TOKEN in production (404 when
	// unset) and open only for local development.
	metricsHandler := middleware.MetricsGuard(getenv("METRICS_TOKEN", ""), getenv("ENVIRONMENT", "development"))(monitoring.Handler())
	router.GET("/metrics", gin.WrapH(metricsHandler))
	// A stable, browser-viewable share link independent of the Flutter build.
	router.GET("/u/:slug", stdMiddleware(apiLimiter.Middleware), stdHandler(profileHandler.Web))
	// Public, indexable area pages. They are the share target for WhatsApp and
	// search results, so they must work without a token or Flutter build.
	router.GET("/places/:county", stdMiddleware(apiLimiter.Middleware), stdHandler(publicDiscovery.Web))
	router.GET("/places/:county/:town", stdMiddleware(apiLimiter.Middleware), stdHandler(publicDiscovery.Web))
	router.GET("/places/:county/:town/:estate", stdMiddleware(apiLimiter.Middleware), stdHandler(publicDiscovery.Web))

	api := router.Group("/api/v1")
	api.Use(stdMiddleware(apiLimiter.Middleware))
	idempotencyStore, err := idempotency.NewGuardedStore()
	if err != nil {
		return nil, nil, err
	}
	api.GET("/i18n/:locale", stdHandler(handlers.Translations))
	// Public, DB-backed legal/help content and app version metadata. These
	// must work before sign-in and for the web client.
	api.GET("/content/pages", stdHandler(appContent.ListPages))
	api.GET("/content/pages/:slug", stdHandler(appContent.GetPage))
	api.GET("/app/releases", stdHandler(appContent.ListReleases))
	api.GET("/app/release", stdHandler(appContent.LatestRelease))
	api.GET("/app/version", stdHandler(appContent.LatestRelease))

	// Register /api/v1/search/* routes on the main API (ES fast path +
	// Postgres fallback). Requires the search service to have been created
	// above; svc/searchHandler are in scope from the earlier block.
	searchGroup := api.Group("/search")
	searchGroup.GET("/locations", stdHandler(searchHandler.SearchLocations))
	searchGroup.GET("/isps", stdHandler(searchHandler.SearchISPs))
	searchGroup.GET("/technicians", stdHandler(searchHandler.SearchTechnicians))
	searchGroup.GET("/suggest", stdHandler(searchHandler.Suggest))
	searchGroup.GET("/health", stdHandler(searchHandler.Health))
	// Provider callbacks authenticate with a configured webhook token/HMAC, not
	// a user JWT.
	api.POST("/payments/webhooks/:provider", stdHandler(paymentHandler.Webhook))
	api.POST("/payments/settlements", stdHandler(paymentHandler.Settlement))

	// Auth group: strict rate limit, no auth required.
	authGroup := api.Group("/auth")
	authGroup.POST("/register", stdMiddleware(authLimiter.Middleware), stdHandler(authHandlerInst.Register))
	authGroup.POST("/login", stdMiddleware(loginLimiter.Middleware), stdHandler(authHandlerInst.Login))
	authGroup.POST("/verify-otp", stdMiddleware(authLimiter.Middleware), stdHandler(authHandlerInst.VerifyOTP))
	authGroup.POST("/refresh", stdMiddleware(authLimiter.Middleware), stdHandler(authHandlerInst.RefreshToken))
	authGroup.POST("/logout", stdHandler(authHandlerInst.Logout))
	authGroup.POST("/forgot-password", stdMiddleware(authLimiter.Middleware), stdHandler(authHandlerInst.ForgotPassword))
	authGroup.POST("/reset-password", stdMiddleware(authLimiter.Middleware), stdHandler(authHandlerInst.ResetPassword))
	api.PUT("/my/password", authHandler("", authHandlerInst.ChangePassword))

	// Social follows connect users of any role. This does not grant employment,
	// job access, or ISP membership to the followed account.
	api.POST("/users/:id/follow", socialUserHandler(followHandler.Follow))
	api.DELETE("/users/:id/follow", socialUserHandler(followHandler.Unfollow))
	api.GET("/users/:id/follow-stats", socialUserHandler(followHandler.Summary))
	api.GET("/users/:id/followers", socialUserHandler(followHandler.Followers))
	api.GET("/users/:id/following", socialUserHandler(followHandler.Following))
	api.GET("/my/follow-stats", socialUserHandler(followHandler.Summary))
	api.GET("/my/followers", socialUserHandler(followHandler.Followers))
	api.GET("/my/following", socialUserHandler(followHandler.Following))
	api.POST("/favorites/:type/:id", socialUserHandler(socialHandler.Favorite))
	api.DELETE("/favorites/:type/:id", socialUserHandler(socialHandler.Unfavorite))
	api.GET("/my/favorites", socialUserHandler(socialHandler.Favorites))
	api.POST("/users/favorites/:type/:id", socialUserHandler(socialHandler.Favorite))
	api.DELETE("/users/favorites/:type/:id", socialUserHandler(socialHandler.Unfavorite))
	api.GET("/users/favorites", socialUserHandler(socialHandler.Favorites))
	api.POST("/reactions/:type/:id", socialUserHandler(socialHandler.React))
	api.DELETE("/reactions/:type/:id", socialUserHandler(socialHandler.Unreact))
	api.GET("/reactions/:type/:id", socialUserHandler(socialHandler.Reactions))
	api.POST("/my/devices", socialUserHandler(socialHandler.RegisterDevice))
	api.DELETE("/my/devices", socialUserHandler(socialHandler.RemoveDevice))
	api.DELETE("/my/devices/:token", socialUserHandler(socialHandler.RemoveDevice))
	api.GET("/my/public-profile", socialUserHandler(profileHandler.Mine))
	api.GET("/profiles/:slug", stdHandler(profileHandler.JSON))
	api.GET("/public/coverage", stdHandler(publicDiscovery.JSON))
	api.POST("/media/upload-signature", authHandler("", mediaHandler.Signature))
	api.POST("/media/upload", authHandler("", mediaHandler.Upload))
	api.GET("/speed-tests/isps", stdHandler(speedTestHandler.ISPOptions))
	api.GET("/speed-tests/payload", stdHandler(speedTestHandler.Payload))
	api.POST("/speed-tests/payload", stdHandler(speedTestHandler.PayloadUpload))
	api.POST("/speed-tests", gin.WrapH(middleware.OptionalAuthMiddleware()(http.HandlerFunc(speedTestHandler.Create))))
	api.GET("/my/speed-tests", authHandlerByRole(map[string]http.HandlerFunc{
		"customer": speedTestHandler.Mine, "technician": speedTestHandler.Mine, "isp": speedTestHandler.Mine,
	}))
	api.GET("/my/speed-tests/:id", authHandlerByRole(map[string]http.HandlerFunc{
		"customer": speedTestHandler.GetSpeedTest, "technician": speedTestHandler.GetSpeedTest, "isp": speedTestHandler.GetSpeedTest,
	}))
	api.DELETE("/my/speed-tests/:id", authHandlerByRole(map[string]http.HandlerFunc{
		"customer": speedTestHandler.DeleteSpeedTest, "technician": speedTestHandler.DeleteSpeedTest, "isp": speedTestHandler.DeleteSpeedTest,
	}))
	api.GET("/my/speed-tests/stats", authHandler("isp", speedTestHandler.ISPStats))
	api.GET("/speed-tests/analytics", stdHandler(speedTestHandler.CountyStats))
	api.GET("/geo/speed-stats", stdHandler(speedTestHandler.CountyStats))
	api.GET("/geo/speed-stats/towns", stdHandler(speedTestHandler.TownStats))
	api.GET("/geo/county-speed-benchmarks", stdHandler(speedTestHandler.CountyBenchmarks))
	api.GET("/admin/speed-tests", authHandler("admin", speedTestHandler.AdminQueue))
	api.PATCH("/admin/speed-tests/:id", authHandler("admin", speedTestHandler.AdminModerate))
	api.POST("/admin/speed-tests/aggregate", authHandler("admin", speedTestHandler.AdminAggregate))

	api.GET("/isps", stdHandler(isp.GetISPs))
	api.GET("/isps/:id", ispDispatcher(isp))
	api.GET("/isps/:id/packages", ispDispatcher(isp))
	api.GET("/isps/:id/reviews", ispDispatcher(isp))
	api.POST("/isps/:id/reviews", authHandler("customer", isp.CreateISPReview))
	api.GET("/isp-packages", stdHandler(isp.ListPackages))
	api.GET("/package-units", stdHandler(isp.ListPackageUnits))

	// Discovery and e-commerce card listings (ISPs, Technicians, Customers with Jobs, and Jobs)
	api.GET("/technicians", stdHandler(cardsHandler.ListTechnicians))
	api.GET("/customers/with-jobs", stdHandler(cardsHandler.ListCustomersWithJobs))
	api.GET("/jobs", stdHandler(cardsHandler.ListJobs))
	api.GET("/cards/isps", stdHandler(cardsHandler.ListISPs))
	api.GET("/cards/technicians", stdHandler(cardsHandler.ListTechnicians))
	api.GET("/cards/customers-with-jobs", stdHandler(cardsHandler.ListCustomersWithJobs))
	api.GET("/cards/jobs", stdHandler(cardsHandler.ListJobs))
	api.GET("/cards/overview", stdHandler(cardsHandler.Overview))
	api.GET("/market-summary", stdHandler(cardsHandler.MarketSummary))
	api.GET("/ecommerce/directory", stdHandler(cardsHandler.Overview))

	api.GET("/geo/locations/search", stdHandler(location.SearchLocations))
	api.GET("/geo/nearby/isps", stdHandler(geoHandler.NearbyISPs))
	api.GET("/geo/nearby/technicians", stdHandler(geoHandler.NearbyTechnicians))
	api.GET("/geo/coverage", stdHandler(geoHandler.Coverage))
	api.GET("/geo/coverage-map", stdHandler(coverageMapHandler.List))
	api.GET("/geo/search", stdHandler(geoHandler.Locations))
	api.GET("/geo/locations/by-county", stdHandler(location.ListCountyLocations))
	api.POST("/geo/locations", authHandler("", location.SubmitLocation))
	api.GET("/geo/locations/:id", stdHandler(location.GetLocation))
	api.GET("/serviceability", stdHandler(installationOperations.CheckServiceability))
	api.POST("/serviceability/waitlist", authHandler("customer", installationOperations.AddWaitlist))
	api.POST("/geo/locations/:id/aliases", authHandler("", location.AddAlias))
	api.GET("/matches/request/:id", authHandler("customer", matchingHandler.Match))
	api.GET("/my/matches", authHandlerByRole(map[string]http.HandlerFunc{"isp": matchingHandler.MyMatches, "technician": matchingHandler.MyMatches}))
	api.POST("/matches/:id/respond", authHandlerByRole(map[string]http.HandlerFunc{"isp": matchingHandler.Respond, "technician": matchingHandler.Respond}))
	api.DELETE("/matches/:id", authHandlerByRole(map[string]http.HandlerFunc{"isp": matchingHandler.Decline, "technician": matchingHandler.Decline}))
	api.DELETE("/matches/:id/decline", authHandlerByRole(map[string]http.HandlerFunc{"isp": matchingHandler.Decline, "technician": matchingHandler.Decline}))

	api.GET("/public/quotations/:code", stdHandler(quotation.Public))
	api.GET("/public/quotations/:code/pdf", stdHandler(quotation.PublicDownload))
	api.POST("/quotations", idempotentAuthHandler("", quotation.Finalize, idempotencyStore))
	api.GET("/quotations", authHandler("", quotation.List))
	api.GET("/quotations/:id", authHandler("", quotation.Get))
	api.PUT("/quotations/:id", authHandlerByRole(map[string]http.HandlerFunc{"isp": quotation.Update, "technician": quotation.Update}))
	api.GET("/documents/:id/download", authHandler("", quotation.DownloadDocument))
	api.POST("/quotations/:id/respond", authHandler("customer", quotation.Respond))
	api.GET("/quotation-units", authHandler("", quotation.Units))
	api.POST("/quotation-units", authHandler("", quotation.CreateUnit))
	api.GET("/tax-rates", authHandler("", admin.MyTaxRates))
	api.POST("/tax-rates", authHandler("", admin.CreateCustomTaxRate))
	api.DELETE("/tax-rates/:id", authHandler("", admin.DeleteTaxRate))
	api.GET("/my/business-profile", authHandler("", admin.MyBusinessProfile))
	api.PUT("/my/business-profile", authHandler("", admin.MyBusinessProfile))

	api.POST("/installations", idempotentAuthHandlerByRole(map[string]http.HandlerFunc{"customer": client.CreateInstallation, "isp": client.CreateInstallation, "technician": client.CreateInstallation}, idempotencyStore))
	api.PUT("/installations/*path", authHandler("isp", ispEndpoints.UpdateInstallation))
	api.GET("/my/jobs", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.GetJobs, "isp": ispEndpoints.GetJobs}))
	api.POST("/my/jobs", idempotentAuthHandlerByRole(map[string]http.HandlerFunc{"customer": client.CreateJob, "isp": client.CreateJob, "technician": client.CreateJob}, idempotencyStore))
	api.GET("/my/jobs/:id", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.GetJobApplications, "isp": ispEndpoints.GetJob}))
	api.PUT("/my/jobs/:id", authHandler("customer", client.AssignJob))
	api.PATCH("/my/jobs/:id", authHandler("customer", client.SetJobAvailability))
	api.DELETE("/my/jobs/:id", authHandler("customer", client.DeleteJob))
	api.POST("/my/jobs/:id/terminate", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.TerminateJob, "isp": client.TerminateJob, "technician": client.TerminateJob}))

	api.GET("/my/installations", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.GetInstallations, "isp": ispEndpoints.GetInstallations}))
	api.GET("/my/profile", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.GetProfile, "isp": ispEndpoints.GetProfile, "technician": technician.GetProfile}))
	api.PUT("/my/profile", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.UpdateProfile, "isp": ispEndpoints.UpdateProfile, "technician": client.UpdateProfile}))
	api.PATCH("/my/profile", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.UpdateProfile, "isp": ispEndpoints.UpdateProfile, "technician": client.UpdateProfile}))
	api.GET("/my/profile/completion", authHandler("", client.GetProfileCompletion))
	api.GET("/my/missing-fields", authHandler("", client.GetProfileCompletion))
	api.PATCH("/my/profile/fill-missing", authHandler("", client.FillMissingProfile))
	api.POST("/my/profile/fill-missing", authHandler("", client.FillMissingProfile))
	api.PATCH("/my/profile/complete", authHandler("", client.FillMissingProfile))
	api.PATCH("/my/display-name", authHandler("", client.UpdateDisplayName))
	api.PUT("/my/display-name", authHandler("", client.UpdateDisplayName))
	api.PATCH("/users/display-name", authHandler("", client.UpdateDisplayName))
	api.PATCH("/my/account-type", authHandler("", client.ChangeAccountType))
	api.POST("/my/account-type", authHandler("", client.ChangeAccountType))
	api.PUT("/my/account-type", authHandler("", client.ChangeAccountType))
	api.PATCH("/users/account-type", authHandler("", client.ChangeAccountType))
	api.DELETE("/my/profile", socialUserHandler(client.RequestDeleteProfile))
	api.GET("/my/referrals", authHandler("customer", referralHandler.Summary))

	api.POST("/my/technicians", authHandler("isp", ispEndpoints.AddTechnician))
	api.POST("/my/technicians/:id/link", authHandler("isp", ispEndpoints.LinkTechnician))
	api.GET("/my/technicians", authHandler("isp", ispEndpoints.ListCompanyTechnicians))
	api.GET("/my/technicians/direct", authHandler("isp", ispEndpoints.GetTechnicians))
	api.GET("/my/technicians/all", authHandler("isp", ispEndpoints.GetTechnicians))
	api.POST("/my/technicians/:id/end", authHandler("isp", ispEndpoints.EndTechnicianLink))
	api.DELETE("/my/technicians/:id", authHandler("isp", ispEndpoints.RemoveTechnician))
	api.DELETE("/my/technicians/:id/link", authHandler("isp", ispEndpoints.EndTechnicianLink))
	api.PATCH("/my/technicians/:id/status", authHandler("isp", ispEndpoints.SetTechnicianStatus))
	api.POST("/my/technicians/:id/suspend", authHandler("isp", ispEndpoints.SetTechnicianStatus))
	api.POST("/my/technicians/:id/activate", authHandler("isp", ispEndpoints.SetTechnicianStatus))
	api.PATCH("/my/technicians/:id/account-type", authHandler("isp", ispEndpoints.ChangeTechnicianAccountType))
	api.PUT("/my/technicians/:id/account-type", authHandler("isp", ispEndpoints.ChangeTechnicianAccountType))
	api.POST("/my/vacancies", authHandler("isp", vacancies.Create))
	api.GET("/my/vacancies", authHandler("isp", vacancies.List))
	api.DELETE("/my/vacancies/:id", authHandler("isp", vacancies.Close))
	api.GET("/my/vacancies/:id/applications", authHandler("isp", vacancies.Applications))
	api.PATCH("/my/vacancies/:id/applications/:application_id", authHandler("isp", vacancies.Decide))
	api.POST("/vacancies/:id/apply", authHandler("technician", vacancies.Apply))
	api.DELETE("/vacancies/:id/application", authHandler("technician", vacancies.Withdraw))
	api.DELETE("/vacancies/:id/apply", authHandler("technician", vacancies.Withdraw))
	api.POST("/my/technician-work-requests", authHandler("isp", ispEndpoints.CreateTechnicianWorkRequest))
	api.GET("/my/isp-jobs", authHandler("isp", ispEndpoints.GetJobs))
	api.GET("/my/isp-jobs/:id", authHandler("isp", ispEndpoints.GetJob))
	api.PUT("/my/requests/:id/assign-technician", authHandler("isp", ispEndpoints.AssignTechnician))
	api.GET("/technicians/:id/profile", stdHandler(technician.GetPublicProfile))
	api.GET("/technicians/:id/availability", stdHandler(availabilityHandler.Slots))
	api.POST("/technicians/:id/requests", authHandlerByRole(map[string]http.HandlerFunc{"customer": technician.CreateJobRequest, "isp": technician.CreateJobRequest, "technician": technician.CreateJobRequest}))
	api.POST("/technicians/:id/reviews", authHandler("customer", technician.CreateTechnicianReview))
	api.GET("/technicians/:id/reviews", stdHandler(technician.GetTechnicianReviews))
	api.DELETE("/reviews/:id", authHandler("", technician.DeleteReview))
	api.DELETE("/technicians/:id", authHandler("isp", ispEndpoints.RemoveTechnician))

	api.PUT("/my/portfolio/profile", authHandler("technician", technician.UpdatePortfolioProfile))
	api.GET("/my/skills", authHandler("technician", technician.GetMySkills))
	api.POST("/my/skills", authHandler("technician", technician.AddSkill))
	api.DELETE("/my/skills", authHandler("technician", technician.RemoveSkill))
	api.DELETE("/my/skills/:skill", authHandler("technician", technician.RemoveSkill))
	api.PUT("/my/availability", authHandler("technician", availabilityHandler.Replace))
	api.POST("/my/availability/exceptions", authHandler("technician", availabilityHandler.AddException))
	api.DELETE("/my/availability/exceptions", authHandler("technician", availabilityHandler.DeleteException))
	api.DELETE("/my/availability/exceptions/:date", authHandler("technician", availabilityHandler.DeleteException))
	api.GET("/my/portfolio/posts", authHandler("technician", technician.GetMyPortfolioPosts))
	api.POST("/my/portfolio/posts", authHandler("technician", technician.CreatePortfolioPost))
	api.PUT("/my/portfolio/posts/:id", authHandler("technician", technician.UpdatePortfolioPost))
	api.DELETE("/my/portfolio/posts/:id", authHandler("technician", technician.DeletePortfolioPost))

	// Provider Showcase Posts & Comments (ISPs & Technicians)
	api.GET("/posts/user/:id", stdHandler(showcase.GetUserPosts))
	api.POST("/posts", authHandler("", showcase.CreatePost))
	api.DELETE("/posts/:id", authHandler("", showcase.DeletePost))
	api.POST("/posts/:id/like", authHandler("", showcase.ToggleLike))
	api.GET("/posts/:id/comments", stdHandler(showcase.GetComments))
	api.POST("/posts/:id/comments", authHandler("", showcase.AddComment))
	api.DELETE("/posts/comments/:id", authHandler("", showcase.DeleteComment))

	api.GET("/my/packages", authHandler("isp", ispEndpoints.ListMyPackages))
	api.POST("/my/packages", authHandler("isp", ispEndpoints.CreatePackage))
	api.PUT("/packages/:id/prices", authHandler("isp", ispEndpoints.SetPackageCountyPrice))
	api.POST("/packages/:id/archive", authHandler("isp", ispEndpoints.ArchivePackage))
	api.POST("/my/packages/:id/archive", authHandler("isp", ispEndpoints.ArchivePackage))
	api.PUT("/packages/:id", authHandler("isp", ispEndpoints.UpdatePackage))
	api.DELETE("/packages/:id", authHandler("isp", ispEndpoints.DeletePackage))
	api.DELETE("/my/packages/:id", authHandler("isp", ispEndpoints.DeletePackage))
	api.POST("/package-reservations", authHandler("customer", client.ReservePackage))
	api.POST("/package-reservations/:id/subscribe", authHandler("customer", client.SubscribePackage))
	api.GET("/my/subscriptions", authHandlerByRole(map[string]http.HandlerFunc{"isp": ispEndpoints.ListSubscriptions, "customer": client.ListSubscriptions}))
	api.PUT("/subscriptions/:id", authHandlerByRole(map[string]http.HandlerFunc{"isp": ispEndpoints.UpdateSubscription, "customer": client.UpdateSubscription}))
	api.PATCH("/subscriptions/:id/auto-renew", authHandler("customer", client.SetSubscriptionAutoRenew))
	api.POST("/subscriptions/:id/usage", authHandler("isp", ispEndpoints.RecordSubscriptionUsage))

	api.GET("/my/coverage", authHandler("isp", ispEndpoints.GetCoverageAreas))
	api.POST("/my/coverage", authHandler("isp", ispEndpoints.AddCoverageArea))
	api.DELETE("/my/coverage/areas/:id", authHandler("isp", ispEndpoints.DeleteCoverageArea))
	api.POST("/my/coverage/polygons", authHandler("isp", coverageMapHandler.Create))
	api.DELETE("/my/coverage/polygons/:id", authHandler("isp", coverageMapHandler.Delete))
	api.DELETE("/coverage/polygons/:id", authHandler("", coverageMapHandler.Delete))
	api.DELETE("/admin/coverage/polygons/:id", authHandler("admin", coverageMapHandler.Delete))
	api.GET("/my/coverage/recommendations", authHandler("isp", ispEndpoints.GetCoverageRecommendations))
	api.GET("/my/serviceability", authHandler("isp", installationOperations.ListMyServiceability))
	api.POST("/my/serviceability", authHandler("isp", installationOperations.UpsertServiceability))
	api.DELETE("/my/serviceability/:id", authHandler("isp", installationOperations.DeleteServiceability))
	api.GET("/my/serviceability/waitlist", authHandler("isp", installationOperations.ListWaitlist))
	api.GET("/my/notifications", authHandler("isp", ispEndpoints.GetNotifications))
	api.PUT("/my/notifications/:id", authHandler("isp", ispEndpoints.ReadNotification))
	api.DELETE("/my/notifications/:id", authHandler("isp", notificationsHandler.Delete))
	api.GET("/my/notifications/stream", authHandler("", ispEndpoints.StreamNotifications))
	api.GET("/notifications", authHandler("", notificationsHandler.List))
	api.POST("/realtime/socket-ticket", authHandler("", handlers.IssueRealtimeTicket))
	api.GET("/notifications/socket", stdHandler(notificationsHandler.Socket))
	api.DELETE("/notifications", authHandler("", notificationsHandler.Clear))
	api.GET("/notifications/unread-count", authHandler("", notificationsHandler.UnreadCount))
	api.PUT("/notifications/read-all", authHandler("", notificationsHandler.ReadAll))
	api.PUT("/notifications/:id/read", authHandler("", notificationsHandler.Read))
	api.DELETE("/notifications/:id", authHandler("", notificationsHandler.Delete))
	api.GET("/notifications/stream", authHandler("", notificationsHandler.Stream))
	api.GET("/available-jobs", authHandlerByRole(map[string]http.HandlerFunc{"technician": technician.GetAvailableJobs, "isp": technician.GetAvailableJobs}))
	api.GET("/my/technician-jobs", authHandler("technician", technician.GetJobs))
	api.GET("/my/earnings", authHandler("technician", earningsHandler.Dashboard))
	api.GET("/jobs/:id", authHandlerByRole(map[string]http.HandlerFunc{"customer": client.GetParticipantJob, "technician": client.GetParticipantJob, "isp": client.GetParticipantJob}))
	api.POST("/jobs/:id/apply", authHandlerByRole(map[string]http.HandlerFunc{"isp": technician.ApplyToJob, "technician": technician.ApplyToJob}))
	api.PUT("/jobs/:id", authHandlerByRole(map[string]http.HandlerFunc{"isp": technician.UpdateJobStatus, "technician": technician.UpdateJobStatus}))
	api.GET("/jobs/:id/stream", authHandler("", realtimeHandler.JobStream))
	api.GET("/jobs/:id/events", authHandler("", realtimeHandler.Events))
	api.GET("/jobs/:id/location", authHandler("", realtimeHandler.GetLocation))
	api.POST("/jobs/:id/installation-proof", authHandler("technician", installationOperations.SaveProof))
	api.GET("/jobs/:id/installation-proof", authHandler("", installationOperations.GetProof))
	api.POST("/jobs/:id/installation-confirm", authHandler("customer", installationOperations.ConfirmProof))

	// Job Handover & Escrow Release via Dynamic QR Code Pairing
	api.POST("/jobs/:id/pairing-qr", authHandler("technician", jobPairingHandler.GeneratePairingQR))
	api.GET("/jobs/:id/pairing-status", authHandler("", jobPairingHandler.GetPairingStatus))
	api.POST("/jobs/:id/confirm-pairing", authHandler("customer", jobPairingHandler.ConfirmPairing))
	api.POST("/my/jobs/:id/pairing-qr", authHandler("technician", jobPairingHandler.GeneratePairingQR))
	api.GET("/my/jobs/:id/pairing-status", authHandler("", jobPairingHandler.GetPairingStatus))
	api.POST("/my/jobs/:id/confirm-pairing", authHandler("customer", jobPairingHandler.ConfirmPairing))
	api.POST("/jobs/:id/location", authHandler("technician", realtimeHandler.UpdateLocation))
	api.GET("/jobs/:id/messages", authHandler("", chatHandler.List))
	api.POST("/jobs/:id/messages", authHandler("", chatHandler.Send))
	api.POST("/jobs/:id/messages/read", authHandler("", chatHandler.MarkRead))
	api.GET("/jobs/:id/messages/socket", stdHandler(chatHandler.Socket))
	api.GET("/chat/socket", stdHandler(chatHandler.UserSocket))
	api.GET("/my/conversations", authHandler("", chatHandler.Conversations))
	api.DELETE("/jobs/messages/:id", authHandler("", chatHandler.Delete))
	api.DELETE("/chat/messages/:id", authHandler("", chatHandler.Delete))
	api.POST("/jobs/:id/payments", idempotentAuthHandler("customer", paymentHandler.Initiate, idempotencyStore))
	api.GET("/jobs/:id/escrow", authHandler("", paymentHandler.GetEscrow))
	api.POST("/escrows/:id/release", idempotentAuthHandler("customer", paymentHandler.Release, idempotencyStore))
	api.POST("/jobs/:id/warranty-claims", authHandler("customer", warrantyHandler.Create))
	api.POST("/jobs/:id/disputes", authHandler("", disputeHandler.Create))
	api.GET("/disputes/:id", authHandler("", disputeHandler.Get))
	api.POST("/disputes/:id/comments", authHandler("", disputeHandler.Comment))
	api.DELETE("/disputes/:id", authHandler("", disputeHandler.Withdraw))
	api.POST("/disputes/:id/withdraw", authHandler("", disputeHandler.Withdraw))
	api.POST("/disputes/:id/cancel", authHandler("", disputeHandler.Withdraw))
	api.POST("/flags", authHandler("", customerFlagHandler.Create))
	api.GET("/my/flags", authHandler("", customerFlagHandler.ListMine))
	api.POST("/flags/:id/cancel", authHandler("", customerFlagHandler.Cancel))
	api.POST("/identity/verify", authHandler("", identityHandler.Submit))
	api.POST("/identity-verifications", authHandler("", identityHandler.Submit))
	api.POST("/technicians/identity-verification", authHandler("", identityHandler.Submit))
	api.GET("/identity/status", authHandler("", identityHandler.GetStatus))
	api.GET("/identity/me", authHandler("", identityHandler.GetStatus))
	api.GET("/my/identity-verification", authHandler("", identityHandler.GetStatus))
	api.GET("/warranty-claims", authHandler("", warrantyHandler.List))
	api.PATCH("/warranty-claims/:id", authHandlerByRole(map[string]http.HandlerFunc{"isp": warrantyHandler.Resolve, "technician": warrantyHandler.Resolve}))

	api.GET("/admin/deletion-requests", authHandler("admin", admin.GetDeletionRequests))
	api.GET("/promotions", stdHandler(promotion.Active))
	api.POST("/promotions/:id/events", gin.WrapH(middleware.OptionalAuthMiddleware()(http.HandlerFunc(promotion.Track))))
	api.POST("/promotions/:id/enquiry", authHandler("", promotion.CreateEnquiry))
	api.GET("/my/promotions", socialUserHandler(promotion.ListMine))
	api.GET("/my/promotions/:id", socialUserHandler(promotion.GetMine))
	api.POST("/my/promotions", socialUserHandler(promotion.Create))
	api.POST("/my/promotions/:id/renew", socialUserHandler(promotion.Renew))
	api.POST("/my/promotions/:id/cancel", socialUserHandler(promotion.Cancel))
	api.GET("/my/promotions/:id/insights", socialUserHandler(promotion.Insights))
	api.GET("/my/promotions/:id/payments", socialUserHandler(promotion.Payments))
	api.GET("/my/promotions/:id/enquiries", socialUserHandler(promotion.Enquiries))
	api.GET("/admin/promotions", authHandler("admin", promotion.AdminList))
	api.GET("/admin/promotions/:id", authHandler("admin", promotion.AdminGet))
	api.GET("/admin/promotions/:id/insights", authHandler("admin", promotion.Insights))
	api.GET("/admin/promotions/:id/payments", authHandler("admin", promotion.Payments))
	api.GET("/admin/promotions/:id/enquiries", authHandler("admin", promotion.Enquiries))
	api.PATCH("/admin/promotions/:id", authHandler("admin", promotion.AdminSetStatus))
	api.POST("/admin/promotions/:id/approve", authHandler("admin", promotion.AdminApprove))
	api.POST("/admin/promotions/:id/reject", authHandler("admin", promotion.AdminReject))
	api.POST("/admin/promotions/:id/payments/:payment_id/confirm", authHandler("admin", promotion.AdminConfirmPayment))
	api.GET("/billing-systems", stdHandler(billing.List))
	api.GET("/billing-systems/matches", authHandler("", billing.DirectoryMatches))
	api.GET("/billing-systems/:id/related", stdHandler(billing.RelatedBillingSystems))
	api.GET("/billing-systems/:id/announcements", stdHandler(billing.Announcements))
	api.POST("/billing-systems/:id/announcements", authHandler("", billing.CreateAnnouncement))
	api.GET("/billing-systems/:id", stdHandler(billing.Get))
	api.GET("/billing-providers", stdHandler(billing.Providers))
	api.GET("/billing-providers/:id", stdHandler(billing.Provider))
	api.PUT("/billing-providers/:id", authHandler("", billing.UpdateProvider))
	api.POST("/billing-systems", authHandler("", billing.Create))
	api.PUT("/billing-systems/:id", authHandler("", billing.Update))
	api.PATCH("/billing-systems/:id", authHandler("", billing.Update))
	api.POST("/billing-systems/:id/archive", authHandler("", billing.Archive))
	api.GET("/billing-systems/:id/my-permissions", authHandler("", billing.MyPermissions))
	api.GET("/me/provider-access", authHandler("", billing.ProviderAccess))
	api.GET("/provider/me/billing-systems", authHandler("", billing.ProviderSystems))
	api.GET("/provider/:id/profile", authHandler("", billing.ProviderProfile))
	api.GET("/provider/:id/members", authHandler("", billing.ProviderMembers))
	api.GET("/provider/:id/audit-activity", authHandler("", billing.ProviderAuditActivity))
	api.POST("/provider/:id/invitations", authHandler("", billing.InviteProviderMember))
	api.POST("/provider-invitations/:id/accept", authHandler("", billing.AcceptProviderInvitation))
	api.DELETE("/provider/:id/members/:member_id", authHandler("", billing.RemoveProviderMember))
	api.POST("/billing-systems/:id/invitations", authHandler("", billing.InviteSystemMember))
	api.POST("/billing-system-invitations/:id/accept", authHandler("", billing.AcceptSystemInvitation))
	api.GET("/isp/me/billings", authHandler("", billing.MyBillings))
	api.POST("/isp/me/billings", authHandler("", billing.AddMyBilling))
	api.DELETE("/isp/me/billings/:id", authHandler("", billing.RemoveMyBilling))
	api.PATCH("/isp/me/billings/:id/primary", authHandler("", billing.PrimaryMyBilling))
	api.POST("/billing-systems/:id/votes", authHandler("", billing.Vote))
	api.GET("/billing-systems/:id/votes/me", authHandler("", billing.MyVote))
	api.DELETE("/billing-systems/:id/votes", authHandler("", billing.DeleteVote))
	api.GET("/billing-systems/:id/pricing", stdHandler(billing.Pricing))
	api.PUT("/billing-systems/:id/pricing", authHandler("", billing.UpsertPricing))
	api.GET("/billing-systems/:id/reviews", stdHandler(billing.Reviews))
	api.POST("/billing-systems/:id/reviews", authHandler("", billing.CreateReview))
	api.POST("/billing-systems/:id/reviews/:review_id/reply", authHandler("", billing.ReplyReview))
	api.POST("/billing-systems/:id/flags", authHandler("", billing.Flag))
	api.POST("/billing-systems/:id/claims", authHandler("", billing.CreateOwnershipClaim))
	api.GET("/billing-claims", authHandler("", billing.MyClaims))
	api.GET("/billing-claims/received", authHandler("", billing.ReceivedClaims))
	api.GET("/billing-claims/:id", authHandler("", billing.GetClaim))
	api.POST("/billing-claims/:id/dispute", authHandler("", billing.RespondClaim))
	api.POST("/billing-claims/:id/approve-transfer", authHandler("", billing.RespondClaim))
	api.POST("/billing-claims/:id/report-abuse", authHandler("", billing.RespondClaim))
	api.POST("/billing-claims/:id/withdraw", authHandler("", billing.WithdrawClaim))
	api.POST("/billing-claims/:id/evidence", authHandler("", billing.ClaimEvidence))
	api.POST("/billing-claims/:id/appeal", authHandler("", billing.AppealClaim))
	api.GET("/billing-systems/:id/protection", stdHandler(billing.Protection))
	api.GET("/billing-systems/:id/protections", stdHandler(billing.SystemProtections))
	api.GET("/my/billing-notifications/preferences", authHandler("", billing.NotificationPreferences))
	api.PUT("/my/billing-notifications/preferences", authHandler("", billing.UpdateNotificationPreferences))
	api.POST("/billing-systems/:id/protection-orders", authHandler("", billing.CreateProtectionOrder))
	api.POST("/billing-protection-payments/webhooks/:provider", stdHandler(billing.ProtectionPaymentWebhook))
	api.PUT("/billing-systems/:id/verification", authHandler("admin", billing.VerifyOwnership))
	api.GET("/admin/content/pages", authHandler("admin", appContent.AdminListPages))
	api.POST("/support-reports", authHandler("", supportReports.Create))
	api.GET("/my/support-reports", authHandler("", supportReports.Mine))
	api.GET("/admin/support-reports", authHandler("admin", supportReports.AdminList))
	api.PATCH("/admin/support-reports/:id", authHandler("admin", supportReports.AdminUpdate))
	api.GET("/admin/content/pages/:id", authHandler("admin", appContent.AdminGetPage))
	api.POST("/admin/content/pages", authHandler("admin", appContent.AdminCreatePage))
	api.PUT("/admin/content/pages/:id", authHandler("admin", appContent.AdminUpdatePage))
	api.DELETE("/admin/content/pages/:id", authHandler("admin", appContent.AdminDeletePage))
	api.GET("/admin/app-releases", authHandler("admin", appContent.AdminListReleases))
	api.POST("/admin/app-releases", authHandler("admin", appContent.AdminCreateRelease))
	api.PUT("/admin/app-releases/:id", authHandler("admin", appContent.AdminUpdateRelease))
	api.POST("/admin/app-releases/:id/publish", authHandler("admin", appContent.AdminPublishRelease))
	api.POST("/admin/app-releases/:id/archive", authHandler("admin", appContent.AdminArchiveRelease))
	api.GET("/admin/billing-flags", authHandler("admin", billing.AdminFlags))
	api.PATCH("/admin/billing-flags/:id", authHandler("admin", billing.ResolveFlag))
	api.GET("/admin/billing-claims", authHandler("admin", billing.AdminClaimsV2))
	api.PATCH("/admin/billing-claims/:id", authHandler("admin", billing.ResolveClaim))
	api.GET("/admin/billing-claims/:id", authHandler("admin", billing.GetClaim))
	api.POST("/admin/billing-claims/:id/decision", authHandler("admin", billing.DecideClaim))
	api.POST("/admin/billing-claims/:id/request-evidence", authHandler("admin", billing.RequestClaimEvidence))
	api.GET("/admin/billing-protections", authHandler("admin", billing.AdminProtections))
	api.GET("/admin/billing-protections/pending", authHandler("admin", billing.PendingProtections))
	api.POST("/admin/billing-protections/:id/activate", authHandler("admin", billing.ActivateProtection))
	api.POST("/admin/billing-protections/:id/suspend", authHandler("admin", billing.ChangeProtectionStatus))
	api.POST("/admin/billing-protections/:id/revoke", authHandler("admin", billing.ChangeProtectionStatus))
	api.GET("/admin/billing/notifications/metrics", authHandler("admin", billing.AdminDeliveryMetrics))
	api.GET("/admin/billing/notifications/deliveries", authHandler("admin", billing.AdminListDeliveries))
	api.POST("/admin/billing/notifications/deliveries/:id/retry", authHandler("admin", billing.AdminRetryDelivery))
	api.POST("/admin/users", authHandler("admin", admin.CreateUser))
	api.GET("/admin/users", authHandler("admin", admin.ListUsers))
	api.PATCH("/admin/users/:id", authHandler("admin", admin.UpdateUser))
	api.PATCH("/admin/users/:id/account-type", authHandler("admin", admin.ChangeUserAccountType))
	api.PUT("/admin/users/:id/account-type", authHandler("admin", admin.ChangeUserAccountType))
	api.PATCH("/admin/users/:id/role", authHandler("admin", admin.ChangeUserAccountType))
	api.PATCH("/admin/users/:id/status", authHandler("admin", admin.SetUserStatus))
	api.POST("/admin/users/:id/flag", authHandler("admin", admin.FlagUser))
	api.GET("/admin/settlements/outbox", authHandler("admin", admin.SettlementOutbox))
	api.POST("/admin/settlements/outbox/:id/retry", authHandler("admin", admin.RetrySettlement))
	api.GET("/admin/tax-rates", authHandler("admin", admin.TaxRates))
	api.POST("/admin/tax-rates", authHandler("admin", admin.CreateTaxRate))
	api.DELETE("/admin/tax-rates/:id", authHandler("admin", admin.DeleteTaxRate))
	api.POST("/admin/system-units", authHandler("admin", admin.CreateSystemUnit))
	api.PUT("/admin/business-profiles/:id", authHandler("admin", admin.BusinessProfile))
	api.PUT("/admin/packages/:id/moderate", authHandler("admin", admin.ModeratePackage))
	api.POST("/admin/audit/export", authHandler("admin", admin.AuditExport))
	api.GET("/admin/audit", authHandler("admin", admin.AuditList))
	api.GET("/admin/audit-logs", authHandler("admin", admin.AuditList))
	api.DELETE("/admin/audit", authHandler("admin", admin.AuditDelete))
	api.GET("/admin/database/overview", authHandler("admin", admin.DatabaseOverview))
	api.GET("/admin/database/stats", authHandler("admin", admin.DatabaseOverview))
	api.POST("/admin/retention/purge-expired", authHandler("admin", admin.PurgeExpiredRetention))
	api.DELETE("/admin/retention/expired", authHandler("admin", admin.PurgeExpiredRetention))
	api.POST("/admin/approve-deletion", authHandler("admin", admin.ApproveDeletion))
	api.DELETE("/admin/deletion-requests/:id", authHandler("admin", admin.ApproveDeletion))
	api.DELETE("/admin/users/:id", authHandler("admin", admin.ApproveDeletion))
	api.GET("/admin/reviews", authHandler("admin", reviewAdmin.Pending))
	api.PUT("/admin/reviews/:id", authHandler("admin", reviewAdmin.Moderate))
	api.DELETE("/admin/reviews/:id", authHandler("admin", technician.DeleteReview))
	api.POST("/admin/sms", authHandler("admin", smsAdmin.Send))
	api.GET("/admin/sms/balance", authHandler("admin", smsAdmin.Balance))
	api.GET("/admin/sms/profile", authHandler("admin", smsAdmin.Profile))
	api.GET("/admin/sms/contacts", authHandler("admin", smsAdmin.ContactGroups))
	api.POST("/admin/sms/contacts/:group_id", authHandler("admin", smsAdmin.StoreContact))
	api.POST("/admin/critical-alerts", authHandler("admin", criticalAlerts.Send))
	api.GET("/admin/disputes", authHandler("admin", disputeHandler.AdminList))
	api.PATCH("/admin/disputes/:id", authHandler("admin", disputeHandler.Resolve))
	api.DELETE("/admin/disputes/:id", authHandler("admin", disputeHandler.Withdraw))
	api.GET("/admin/flags", authHandler("admin", customerFlagHandler.AdminList))
	api.PATCH("/admin/flags/:id", authHandler("admin", customerFlagHandler.AdminReview))
	api.GET("/admin/monitoring", authHandler("admin", customerFlagHandler.AdminMonitoring))
	api.GET("/admin/monitoring/:user_id/activity", authHandler("admin", customerFlagHandler.AdminActivity))
	api.DELETE("/admin/monitoring/:user_id", authHandler("admin", customerFlagHandler.AdminReleaseMonitoring))
	api.GET("/admin/identity-verifications", authHandler("admin", identityHandler.AdminList))
	api.GET("/admin/identity-verifications/:id", authHandler("admin", identityHandler.AdminGet))
	api.POST("/admin/identity-verifications/:id/verify", authHandler("admin", identityHandler.AdminApprove))
	api.POST("/admin/identity-verifications/:id/approve", authHandler("admin", identityHandler.AdminApprove))
	api.POST("/admin/identity-verifications/:id/reject", authHandler("admin", identityHandler.AdminReject))
	api.POST("/reviews/:id/report", authHandler("", technician.ReportReview))

	handler := middleware.RequestLogger(log.Default())(monitoring.Middleware("api", router))
	return handler, matcher, nil
}

func stdHandler(handler http.HandlerFunc) gin.HandlerFunc { return gin.WrapF(handler) }

func stdMiddleware(mw func(http.Handler) http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		called := false
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			c.Request = r
			c.Next()
		})).ServeHTTP(c.Writer, c.Request)
		if !called && !c.IsAborted() {
			c.Abort()
		}
	}
}

func authHandler(role string, handler http.HandlerFunc) gin.HandlerFunc {
	return gin.WrapH(middleware.AuthMiddleware(role)(http.HandlerFunc(handler)))
}

func socialUserHandler(handler http.HandlerFunc) gin.HandlerFunc {
	return authHandlerByRole(map[string]http.HandlerFunc{
		"customer": handler, "technician": handler, "isp": handler, "admin": handler,
	})
}

func idempotentAuthHandler(role string, handler http.HandlerFunc, store *idempotency.GuardedStore) gin.HandlerFunc {
	return gin.WrapH(middleware.AuthMiddleware(role)(store.Middleware(handler)))
}

func idempotentAuthHandlerByRole(handlersByRole map[string]http.HandlerFunc, store *idempotency.GuardedStore) gin.HandlerFunc {
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, _ := r.Context().Value("userRole").(string)
		cleanRole := strings.ToLower(strings.TrimSpace(role))
		if handler := handlersByRole[cleanRole]; handler != nil {
			handler(w, r)
			return
		}
		if cleanRole == "both" {
			if handler := handlersByRole["isp"]; handler != nil {
				handler(w, r)
				return
			}
			if handler := handlersByRole["technician"]; handler != nil {
				handler(w, r)
				return
			}
		}
		http.Error(w, "request role is not allowed", http.StatusForbidden)
	})
	return gin.WrapH(middleware.AuthMiddleware("")(store.Middleware(dispatch)))
}

func authHandlerByRole(handlersByRole map[string]http.HandlerFunc) gin.HandlerFunc {
	return gin.WrapH(middleware.AuthMiddleware("")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, _ := r.Context().Value("userRole").(string)
		cleanRole := strings.ToLower(strings.TrimSpace(role))
		if handler := handlersByRole[cleanRole]; handler != nil {
			handler(w, r)
			return
		}
		if cleanRole == "both" {
			if handler := handlersByRole["isp"]; handler != nil {
				handler(w, r)
				return
			}
			if handler := handlersByRole["technician"]; handler != nil {
				handler(w, r)
				return
			}
		}
		if cleanRole == "admin" {
			// Super administrators have access to all user endpoints.
			// Respect ?as=role if provided; otherwise fall back to available handler.
			asRole := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("as")))
			if asRole != "" {
				if handler := handlersByRole[asRole]; handler != nil {
					handler(w, r)
					return
				}
			}
			for _, preferred := range []string{"customer", "isp", "technician"} {
				if handler := handlersByRole[preferred]; handler != nil {
					handler(w, r)
					return
				}
			}
			for _, handler := range handlersByRole {
				if handler != nil {
					handler(w, r)
					return
				}
			}
		}
		// Graceful fallback for authenticated users
		if handler := handlersByRole["customer"]; handler != nil {
			handler(w, r)
			return
		}
		for _, handler := range handlersByRole {
			if handler != nil {
				handler(w, r)
				return
			}
		}
		http.Error(w, "forbidden", http.StatusForbidden)
	})))
}

func readiness(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	writer, reader, redisClient := database.GetWriter(), database.GetReader(), database.GetRedis()
	if writer == nil || reader == nil || redisClient == nil || writer.PingContext(ctx) != nil || reader.PingContext(ctx) != nil || redisClient.Ping(ctx).Err() != nil {
		c.String(http.StatusServiceUnavailable, "dependencies unavailable")
		return
	}
	c.String(http.StatusOK, "ready")
}

func ispDispatcher(h *handlers.ISPHandler) gin.HandlerFunc {
	return stdHandler(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/packages"):
			h.GetISPPackages(w, r)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/reviews"):
			h.GetISPReviews(w, r)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/reviews"):
			middleware.AuthMiddleware("customer")(http.HandlerFunc(h.CreateISPReview)).ServeHTTP(w, r)
		case r.Method == http.MethodGet:
			h.GetISPByID(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// splitAddrsEnv turns a comma-separated list of ES node URLs into a slice.
func splitAddrsEnv(csv string) []string {
	parts := strings.Split(csv, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func envBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if value, err := time.ParseDuration(strings.TrimSpace(os.Getenv(key))); err == nil && value > 0 {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key))); err == nil && value > 0 {
		return value
	}
	return fallback
}
