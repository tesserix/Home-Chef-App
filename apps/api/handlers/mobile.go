package handlers

import (
	"github.com/gin-gonic/gin"
	"github.com/homechef/api/internal/mobileversion"
	"sync"
)

// MobileHandler serves mobile-app-only endpoints that don't fit any
// domain (chef / orders / etc) — currently just the min-version gate.
type MobileHandler struct{}

var (
	mobileHandler     *MobileHandler
	mobileHandlerOnce sync.Once
)

// NewMobileHandler returns a singleton MobileHandler.
func NewMobileHandler() *MobileHandler {
	mobileHandlerOnce.Do(func() {
		mobileHandler = &MobileHandler{}
	})
	return mobileHandler
}

// GetMinVersion returns the minimum + latest app version and store URL
// for the requested platform/app. Source of truth is environment vars
// per Wave 1 backend design §3.1 (v1 simplicity — flipping min-version
// requires a pod restart; acceptable since we rev <1x/month).
//
// Env keys: MIN_VERSION_<APP>_<PLATFORM>, LATEST_VERSION_..., STORE_URL_...
// e.g. MIN_VERSION_VENDOR_IOS, STORE_URL_VENDOR_IOS.
//
// GET /api/v1/mobile/min-version?platform=ios|android&app=vendor
func (h *MobileHandler) GetMinVersion(c *gin.Context) {
	c.JSON(mobileversion.Resolve(c.Query("platform"), c.Query("app")))
}
