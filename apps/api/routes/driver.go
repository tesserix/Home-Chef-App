package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/homechef/api/handlers"
	"github.com/homechef/api/middleware"
)

func registerDriverSelfService(v1 *gin.RouterGroup, auth gin.HandlerFunc) {
	onboarding := handlers.NewDriverOnboardingHandler()
	delivery := handlers.NewDeliveryHandler()
	stripe := handlers.NewStripeConnectHandler()
	driver := v1.Group("/driver", auth, middleware.RequireDelivery())
	driver.GET("/onboarding/status", onboarding.GetDriverOnboardingStatus)
	driver.POST("/onboarding/personal", onboarding.DriverOnboardingPersonal)
	driver.POST("/onboarding/vehicle", onboarding.DriverOnboardingVehicle)
	driver.POST("/onboarding/payout", onboarding.DriverOnboardingPayout)
	driver.POST("/onboarding/submit", onboarding.DriverOnboardingSubmit)
	driver.GET("/onboarding/documents", delivery.GetPartnerDocuments)
	driver.POST("/onboarding/documents", delivery.UploadPartnerDocument)
	driver.POST("/referral/validate", onboarding.ValidateReferralCode)
	driver.GET("/referral/code", onboarding.GetReferralCode)
	driver.GET("/referral/stats", onboarding.GetReferralStats)
	subscription := handlers.NewSubscriptionHandler()
	driver.GET("/subscription/plans", subscription.GetAvailablePlans)
	driver.POST("/subscription/plan", subscription.ChoosePlan)
	self := v1.Group("/delivery", auth, middleware.RequireDelivery())
	self.GET("/profile", delivery.GetProfile)
	self.PUT("/profile", delivery.UpdateProfile)
	self.GET("/stats", delivery.GetStats)
	self.PUT("/online", delivery.ToggleOnline)
	self.PUT("/location", delivery.UpdateLocation)
	self.GET("/current", delivery.GetCurrentDelivery)
	self.GET("/available", delivery.GetAvailableDeliveries)
	self.GET("/orders", delivery.GetDeliveryHistory)
	self.GET("/earnings", delivery.GetEarnings)
	self.POST("/orders/:id/accept", delivery.AcceptDelivery)
	self.PUT("/orders/:id/status", delivery.UpdateDeliveryStatus)
	self.POST("/stripe/connect", stripe.CreateDriverStripeAccount)
	self.GET("/stripe/status", stripe.GetDriverStripeStatus)
	self.POST("/stripe/onboarding-link", stripe.RefreshDriverOnboardingLink)
}
