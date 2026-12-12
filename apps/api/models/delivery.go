package models

import (
	"gorm.io/gorm"
	"time"

	"github.com/google/uuid"
)

type DeliveryStatus string

const (
	DeliveryPending   DeliveryStatus = "pending"
	DeliveryAssigned  DeliveryStatus = "assigned"
	DeliveryAtPickup  DeliveryStatus = "at_pickup"
	DeliveryPickedUp  DeliveryStatus = "picked_up"
	DeliveryInTransit DeliveryStatus = "in_transit"
	DeliveryAtDropoff DeliveryStatus = "at_dropoff"
	DeliveryDelivered DeliveryStatus = "delivered"
	DeliveryFailed    DeliveryStatus = "failed"
	DeliveryReturned  DeliveryStatus = "returned"
	DeliveryCancelled DeliveryStatus = "cancelled"
)

type AgentType string

const (
	AgentInternal   AgentType = "internal"
	AgentFreelance  AgentType = "freelance"
	AgentThirdParty AgentType = "third_party"
)

type VerificationStatus string

const (
	VerificationPending  VerificationStatus = "pending"
	VerificationInReview VerificationStatus = "in_review"
	VerificationApproved VerificationStatus = "approved"
	VerificationRejected VerificationStatus = "rejected"
)

type AssignmentType string

const (
	AssignmentManual     AssignmentType = "manual"
	AssignmentAuto       AssignmentType = "auto"
	AssignmentThirdParty AssignmentType = "third_party"
)

type DeliveryPartner struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID           uuid.UUID  `gorm:"type:uuid;uniqueIndex;not null" json:"userId"`
	VehicleType      string     `gorm:"" json:"vehicleType"` // bike, scooter, car
	VehicleNumber    string     `gorm:"" json:"vehicleNumber"`
	LicenseNumber    string     `gorm:"" json:"licenseNumber"`
	IsVerified       bool       `gorm:"default:false" json:"verified"`
	VerifiedAt       *time.Time `gorm:"" json:"verifiedAt"`
	IsActive         bool       `gorm:"default:true" json:"isActive"`
	IsOnline         bool       `gorm:"default:false" json:"isOnline"`
	CurrentLatitude  float64    `gorm:"" json:"currentLatitude"`
	CurrentLongitude float64    `gorm:"" json:"currentLongitude"`
	Rating           float64    `gorm:"default:0" json:"rating"`
	TotalDeliveries  int        `gorm:"default:0" json:"totalDeliveries"`
	TotalReviews     int        `gorm:"default:0" json:"totalReviews"`

	// Agent classification
	AgentType  AgentType `gorm:"type:varchar(20);default:'freelance'" json:"agentType"`
	EmployeeID string    `gorm:"" json:"employeeId,omitempty"` // For internal agents

	// Shift management
	ShiftStart *time.Time `gorm:"" json:"shiftStart,omitempty"`
	ShiftEnd   *time.Time `gorm:"" json:"shiftEnd,omitempty"`

	// Capacity
	MaxConcurrent int `gorm:"default:1" json:"maxConcurrent"`

	// Performance metrics
	AcceptanceRate  float64 `gorm:"default:0" json:"acceptanceRate"`
	OnTimeRate      float64 `gorm:"default:0" json:"onTimeRate"`
	CSATScore       float64 `gorm:"default:0" json:"csatScore"`
	OfferedCount    int     `gorm:"default:0" json:"offeredCount"`
	AcceptedCount   int     `gorm:"default:0" json:"acceptedCount"`
	CompletedOnTime int     `gorm:"default:0" json:"completedOnTime"`

	// Verification
	VerificationStatus VerificationStatus `gorm:"type:varchar(20);default:'pending'" json:"verificationStatus"`
	VerifiedByID       *uuid.UUID         `gorm:"type:uuid" json:"verifiedById,omitempty"`
	RejectionReason    string             `gorm:"" json:"rejectionReason,omitempty"`

	// Personal details
	State            string `gorm:"type:text" json:"state"`
	Timezone         string `gorm:"type:varchar(64)" json:"timezone"`
	City             string `gorm:"" json:"city"`
	EmergencyContact string `gorm:"" json:"emergencyContact"`
	EmergencyPhone   string `gorm:"" json:"emergencyPhone"`
	// PII companions (#710 P1) — next-of-kin contact for a delivery partner.
	EmergencyContactEnc EncryptedString `gorm:"column:emergency_contact_enc;type:text" json:"-"`
	EmergencyPhoneEnc   EncryptedString `gorm:"column:emergency_phone_enc;type:text" json:"-"`
	EmergencyPhoneBidx  string          `gorm:"column:emergency_phone_bidx;type:text;index" json:"-"`
	DateOfBirth         *time.Time      `gorm:"" json:"dateOfBirth,omitempty"`

	// Extended vehicle details
	VehicleMake         string `gorm:"" json:"vehicleMake"`
	VehicleModel        string `gorm:"" json:"vehicleModel"`
	VehicleYear         int    `gorm:"" json:"vehicleYear"`
	VehicleColor        string `gorm:"" json:"vehicleColor"`
	HasDeliveryBoxSpace bool   `gorm:"default:false" json:"hasDeliveryBoxSpace"` // For bicycle partners

	// Payout info
	BankAccountNumber string `gorm:"" json:"-"`
	BankIFSC          string `gorm:"" json:"-"`
	BankAccountName   string `gorm:"" json:"-"`
	UpiID             string `gorm:"" json:"-"`
	PayoutMethod      string `gorm:"type:varchar(20)" json:"payoutMethod"` // bank_transfer, upi

	// Onboarding tracking
	OnboardingStep     int        `gorm:"default:0" json:"onboardingStep"`
	OnboardingComplete bool       `gorm:"default:false" json:"onboardingComplete"`
	TermsAcceptedAt    *time.Time `gorm:"" json:"termsAcceptedAt,omitempty"`

	// Referral
	ReferralCode string     `gorm:"" json:"referralCode,omitempty"`
	ReferredByID *uuid.UUID `gorm:"type:uuid" json:"referredById,omitempty"`

	// Payment gateway linked accounts
	StripeAccountID string `gorm:"" json:"-"`
	// PaymentProvider controls how earnings are paid out. Column default stays
	// as it was written; the schema change belongs to a tesserix-k8s PR (#1086).
	PaymentProvider string `gorm:"type:varchar(20);default:'cashfree'" json:"paymentProvider"`
	// PayoutCountry is the ISO-3166 alpha-2 country for Stripe Connect
	// onboarding and currency selection.
	PayoutCountry        string `gorm:"type:varchar(2);default:'IN'" json:"payoutCountry"`
	StripeChargesEnabled bool   `gorm:"default:false" json:"stripeChargesEnabled"`
	StripePayoutsEnabled bool   `gorm:"default:false" json:"stripePayoutsEnabled"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt"`

	// Relationships
	User       User                      `gorm:"foreignKey:UserID" json:"user,omitempty"`
	Deliveries []Delivery                `gorm:"foreignKey:DeliveryPartnerID" json:"deliveries,omitempty"`
	Documents  []DeliveryPartnerDocument `gorm:"foreignKey:PartnerID" json:"documents,omitempty"`
	VerifiedBy *User                     `gorm:"foreignKey:VerifiedByID" json:"verifiedBy,omitempty"`
}

// DeliveryPartnerDocument stores verification documents uploaded by delivery partners
type DeliveryPartnerDocument struct {
	ID              uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	PartnerID       uuid.UUID      `gorm:"type:uuid;not null;index" json:"partnerId"`
	Type            PartnerDocType `gorm:"type:varchar(50);not null;index" json:"type"`
	FileName        string         `gorm:"not null" json:"fileName"`
	FilePath        string         `gorm:"not null" json:"-"`
	FileURL         string         `gorm:"-" json:"fileUrl,omitempty"`
	Bucket          string         `gorm:"not null" json:"-"`
	ContentType     string         `gorm:"" json:"contentType"`
	FileSize        int64          `gorm:"" json:"fileSize"`
	Status          DocumentStatus `gorm:"type:varchar(20);default:'pending'" json:"status"`
	RejectionReason string         `gorm:"" json:"rejectionReason,omitempty"`
	CreatedAt       time.Time      `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt       time.Time      `gorm:"autoUpdateTime" json:"updatedAt"`

	Partner DeliveryPartner `gorm:"foreignKey:PartnerID" json:"-"`
}

type PartnerDocType string

const (
	PartnerDocDrivingLicense     PartnerDocType = "driving_license"
	PartnerDocVehicleRC          PartnerDocType = "vehicle_rc"
	PartnerDocInsurance          PartnerDocType = "insurance"
	PartnerDocAadhaar            PartnerDocType = "aadhaar"
	PartnerDocPanCard            PartnerDocType = "pan_card"
	PartnerDocPhoto              PartnerDocType = "photo"
	PartnerDocPoliceVerification PartnerDocType = "police_verification"
	PartnerDocVehicleFront       PartnerDocType = "vehicle_front"
	PartnerDocVehicleBack        PartnerDocType = "vehicle_back"
	PartnerDocVehicleLeft        PartnerDocType = "vehicle_left"
	PartnerDocVehicleRight       PartnerDocType = "vehicle_right"
	PartnerDocVehicleTop         PartnerDocType = "vehicle_top"
	PartnerDocVehicleNumberPlate PartnerDocType = "vehicle_number_plate"
)

// IsVehiclePhoto returns true for vehicle photo types (stored in public bucket like profile photo)
func IsVehiclePhoto(docType PartnerDocType) bool {
	switch docType {
	case PartnerDocVehicleFront, PartnerDocVehicleBack, PartnerDocVehicleLeft,
		PartnerDocVehicleRight, PartnerDocVehicleTop, PartnerDocVehicleNumberPlate:
		return true
	default:
		return false
	}
}

type PartnerDocumentResponse struct {
	ID              uuid.UUID      `json:"id"`
	Type            PartnerDocType `json:"type"`
	FileName        string         `json:"fileName"`
	FileURL         string         `json:"fileUrl,omitempty"`
	Status          DocumentStatus `json:"status"`
	RejectionReason string         `json:"rejectionReason,omitempty"`
	CreatedAt       time.Time      `json:"createdAt"`
}

func (d *DeliveryPartnerDocument) ToResponse() PartnerDocumentResponse {
	return PartnerDocumentResponse{
		ID:              d.ID,
		Type:            d.Type,
		FileName:        d.FileName,
		FileURL:         d.FileURL,
		Status:          d.Status,
		RejectionReason: d.RejectionReason,
		CreatedAt:       d.CreatedAt,
	}
}

type Delivery struct {
	ID      uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	OrderID uuid.UUID `gorm:"type:uuid;uniqueIndex;not null" json:"orderId"`
	// DeliveryPartnerID is nullable: third-party (3PL) deliveries have no
	// internal partner. Own-fleet rows set it; 3PL rows leave it nil and
	// carry the rider via the Rider* fields below, fed by provider webhooks.
	DeliveryPartnerID *uuid.UUID     `gorm:"type:uuid;index" json:"deliveryPartnerId,omitempty"`
	Status            DeliveryStatus `gorm:"type:varchar(20);default:'pending'" json:"status"`

	// Pickup Location (Chef)
	PickupAddressLine1 string  `gorm:"" json:"pickupAddressLine1"`
	PickupAddressCity  string  `gorm:"" json:"pickupAddressCity"`
	PickupLatitude     float64 `gorm:"" json:"pickupLatitude"`
	PickupLongitude    float64 `gorm:"" json:"pickupLongitude"`

	// Dropoff Location (Customer)
	DropoffAddressLine1 string  `gorm:"" json:"dropoffAddressLine1"`
	DropoffAddressCity  string  `gorm:"" json:"dropoffAddressCity"`
	DropoffLatitude     float64 `gorm:"" json:"dropoffLatitude"`
	DropoffLongitude    float64 `gorm:"" json:"dropoffLongitude"`

	// Tracking
	Distance          float64 `gorm:"" json:"distance"`          // in km
	EstimatedDuration int     `gorm:"" json:"estimatedDuration"` // in minutes
	ActualDuration    int     `gorm:"" json:"actualDuration"`

	// Retry / failure tracking
	AttemptNumber int    `gorm:"default:1" json:"attemptNumber"`
	MaxAttempts   int    `gorm:"default:3" json:"maxAttempts"`
	FailureReason string `gorm:"" json:"failureReason,omitempty"` // customer_unavailable, wrong_address, refused, etc.

	// Assignment tracking
	AssignmentType AssignmentType `gorm:"type:varchar(20);default:'manual'" json:"assignmentType"`
	AssignedByID   *uuid.UUID     `gorm:"type:uuid" json:"assignedById,omitempty"`
	OfferExpiresAt *time.Time     `gorm:"" json:"offerExpiresAt,omitempty"`

	// Third-party provider fields (only set when AssignmentType = "third_party")
	ProviderID          *uuid.UUID `gorm:"type:uuid" json:"providerId,omitempty"`
	ExternalDeliveryID  string     `gorm:"" json:"externalDeliveryId,omitempty"`
	ExternalTrackingID  string     `gorm:"" json:"externalTrackingId,omitempty"`
	ExternalTrackingURL string     `gorm:"" json:"externalTrackingUrl,omitempty"`
	ProviderCost        float64    `gorm:"default:0" json:"providerCost"` // what Fe3dr pays the provider

	// 3PL rider — populated from provider webhooks. For own-fleet deliveries
	// the rider's live position lives on DeliveryPartner instead; ToResponse
	// prefers these when set so the customer map shows the real 3PL rider.
	RiderName  string `gorm:"" json:"riderName,omitempty"`
	RiderPhone string `gorm:"" json:"riderPhone,omitempty"`
	// PII companions (#710 P1) — third-party courier rider identity.
	RiderNameEnc   EncryptedString `gorm:"column:rider_name_enc;type:text" json:"-"`
	RiderPhoneEnc  EncryptedString `gorm:"column:rider_phone_enc;type:text" json:"-"`
	RiderLatitude  float64         `gorm:"" json:"riderLatitude,omitempty"`
	RiderLongitude float64         `gorm:"" json:"riderLongitude,omitempty"`
	ProviderStatus string          `gorm:"" json:"providerStatus,omitempty"` // raw provider status, pre-mapping

	// Earnings
	DeliveryFee float64 `gorm:"default:0" json:"deliveryFee"`
	Tip         float64 `gorm:"default:0" json:"tip"`
	TotalPayout float64 `gorm:"default:0" json:"totalPayout"`

	// Timestamps
	AssignedAt   time.Time  `gorm:"autoCreateTime" json:"assignedAt"`
	PickedUpAt   *time.Time `gorm:"" json:"pickedUpAt,omitempty"`
	DeliveredAt  *time.Time `gorm:"" json:"deliveredAt,omitempty"`
	CancelledAt  *time.Time `gorm:"" json:"cancelledAt,omitempty"`
	CancelReason string     `gorm:"" json:"cancelReason,omitempty"`

	// This table had NO timestamps at all, which silently disabled a safety net.
	//
	// services/delivery_failure_reconcile.go — the sweep that catches an order
	// stranded by a failed or returned delivery — filters and orders on
	// `deliveries.updated_at`. Because the column did not exist, all four of its
	// queries failed with SQLSTATE 42703 on every 10-minute tick and the sweep
	// has never run once. A delivery that fails with no webhook follow-up
	// therefore strands its order indefinitely, which is exactly how order
	// HC26072808359105 sat at `ready` with no carrier until a human looked.
	//
	// UpdatedAt is what makes that sweep's grace window meaningful: it is bumped
	// by every provider webhook re-fire, so a row stays inside the window while
	// the provider is still retrying and only becomes actionable once the
	// retries have genuinely stopped.
	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt"`

	// Relationships
	Order           Order             `gorm:"foreignKey:OrderID" json:"order,omitempty"`
	DeliveryPartner DeliveryPartner   `gorm:"foreignKey:DeliveryPartnerID" json:"deliveryPartner,omitempty"`
	AssignedBy      *User             `gorm:"foreignKey:AssignedByID" json:"assignedBy,omitempty"`
	Provider        *DeliveryProvider `gorm:"foreignKey:ProviderID" json:"provider,omitempty"`
}

// DTOs
type DeliveryPartnerResponse struct {
	ID                 uuid.UUID          `json:"id"`
	UserID             uuid.UUID          `json:"userId"`
	VehicleType        string             `json:"vehicleType"`
	IsVerified         bool               `json:"verified"`
	IsOnline           bool               `json:"isOnline"`
	Rating             float64            `json:"rating"`
	TotalDeliveries    int                `json:"totalDeliveries"`
	AgentType          AgentType          `json:"agentType"`
	VerificationStatus VerificationStatus `json:"verificationStatus"`
}

// DeliveryResponse is the customer-facing delivery tracking response.
// Does NOT include driver earnings (TotalPayout) or driver identity (DeliveryPartnerID).
type DeliveryResponse struct {
	ID                uuid.UUID      `json:"id"`
	OrderID           uuid.UUID      `json:"orderId"`
	Status            DeliveryStatus `json:"status"`
	Distance          float64        `json:"distance"`
	EstimatedDuration int            `json:"estimatedDuration"`
	DeliveryFee       float64        `json:"deliveryFee"`
	AssignedAt        time.Time      `json:"assignedAt"`
	PickedUpAt        *time.Time     `json:"pickedUpAt,omitempty"`
	DeliveredAt       *time.Time     `json:"deliveredAt,omitempty"`
	// Location fields for real-time tracking
	CurrentLatitude  float64 `json:"currentLatitude"`
	CurrentLongitude float64 `json:"currentLongitude"`
	DropoffLatitude  float64 `json:"dropoffLatitude"`
	DropoffLongitude float64 `json:"dropoffLongitude"`
	PickupLatitude   float64 `json:"pickupLatitude"`
	PickupLongitude  float64 `json:"pickupLongitude"`
	// 3PL rider identity (safe to expose: a contracted courier, not an internal driver)
	RiderName  string `json:"riderName,omitempty"`
	RiderPhone string `json:"riderPhone,omitempty"`
	// ExternalTrackingURL is the 3PL's hosted live-tracking page (e.g. Shadowfax's
	// customer_track_url). The customer app opens it for a live map, since the
	// Unified API exposes no raw rider GPS for our own map.
	ExternalTrackingURL string `json:"externalTrackingUrl,omitempty"`
}

func (d *Delivery) ToResponse() DeliveryResponse {
	resp := DeliveryResponse{
		ID:                  d.ID,
		OrderID:             d.OrderID,
		Status:              d.Status,
		Distance:            d.Distance,
		EstimatedDuration:   d.EstimatedDuration,
		DeliveryFee:         d.DeliveryFee,
		AssignedAt:          d.AssignedAt,
		PickedUpAt:          d.PickedUpAt,
		DeliveredAt:         d.DeliveredAt,
		DropoffLatitude:     d.DropoffLatitude,
		DropoffLongitude:    d.DropoffLongitude,
		PickupLatitude:      d.PickupLatitude,
		PickupLongitude:     d.PickupLongitude,
		ExternalTrackingURL: d.ExternalTrackingURL,
	}
	// Live rider position. Prefer the 3PL rider coords (fed by provider
	// webhooks) when present; otherwise fall back to the own-fleet partner's
	// position from the preloaded DeliveryPartner relationship. Both default
	// to 0.0 when absent — acceptable for non-tracking contexts.
	if d.RiderLatitude != 0 || d.RiderLongitude != 0 {
		resp.CurrentLatitude = d.RiderLatitude
		resp.CurrentLongitude = d.RiderLongitude
		resp.RiderName = d.RiderName
		resp.RiderPhone = d.RiderPhone
	} else if d.DeliveryPartner.ID != uuid.Nil {
		resp.CurrentLatitude = d.DeliveryPartner.CurrentLatitude
		resp.CurrentLongitude = d.DeliveryPartner.CurrentLongitude
	}
	return resp
}

// DeliveryPartnerDetailResponse includes more info than the basic response
type DeliveryPartnerDetailResponse struct {
	ID               uuid.UUID  `json:"id"`
	UserID           uuid.UUID  `json:"userId"`
	VehicleType      string     `json:"vehicleType"`
	VehicleNumber    string     `json:"vehicleNumber"`
	LicenseNumber    string     `json:"licenseNumber"`
	IsVerified       bool       `json:"verified"`
	VerifiedAt       *time.Time `json:"verifiedAt,omitempty"`
	IsActive         bool       `json:"isActive"`
	IsOnline         bool       `json:"isOnline"`
	CurrentLatitude  float64    `json:"currentLatitude"`
	CurrentLongitude float64    `json:"currentLongitude"`
	Rating           float64    `json:"rating"`
	TotalDeliveries  int        `json:"totalDeliveries"`
	TotalReviews     int        `json:"totalReviews"`
	CreatedAt        time.Time  `json:"createdAt"`
	Name             string     `json:"name,omitempty"`
	Email            string     `json:"email,omitempty"`
	Phone            string     `json:"phone,omitempty"`
	Avatar           string     `json:"avatar,omitempty"`

	// Extended fields
	AgentType          AgentType                 `json:"agentType"`
	EmployeeID         string                    `json:"employeeId,omitempty"`
	MaxConcurrent      int                       `json:"maxConcurrent"`
	AcceptanceRate     float64                   `json:"acceptanceRate"`
	OnTimeRate         float64                   `json:"onTimeRate"`
	CSATScore          float64                   `json:"csatScore"`
	OfferedCount       int                       `json:"offeredCount"`
	AcceptedCount      int                       `json:"acceptedCount"`
	CompletedOnTime    int                       `json:"completedOnTime"`
	VerificationStatus VerificationStatus        `json:"verificationStatus"`
	RejectionReason    string                    `json:"rejectionReason,omitempty"`
	Documents          []PartnerDocumentResponse `json:"documents,omitempty"`

	// Onboarding fields
	State               string `json:"state"`
	Timezone            string `json:"timezone"`
	PayoutCountry       string `json:"payoutCountry"`
	PaymentProvider     string `json:"paymentProvider"`
	City                string `json:"city,omitempty"`
	EmergencyContact    string `json:"emergencyContact,omitempty"`
	EmergencyPhone      string `json:"emergencyPhone,omitempty"`
	VehicleMake         string `json:"vehicleMake,omitempty"`
	VehicleModel        string `json:"vehicleModel,omitempty"`
	VehicleYear         int    `json:"vehicleYear,omitempty"`
	VehicleColor        string `json:"vehicleColor,omitempty"`
	HasDeliveryBoxSpace bool   `json:"hasDeliveryBoxSpace,omitempty"`
	PayoutMethod        string `json:"payoutMethod,omitempty"`
	OnboardingStep      int    `json:"onboardingStep"`
	OnboardingComplete  bool   `json:"onboardingComplete"`
	ReferralCode        string `json:"referralCode,omitempty"`
}

func (p *DeliveryPartner) ToDetailResponse() DeliveryPartnerDetailResponse {
	resp := DeliveryPartnerDetailResponse{
		ID:                 p.ID,
		UserID:             p.UserID,
		VehicleType:        p.VehicleType,
		VehicleNumber:      p.VehicleNumber,
		LicenseNumber:      p.LicenseNumber,
		IsVerified:         p.IsVerified,
		VerifiedAt:         p.VerifiedAt,
		IsActive:           p.IsActive,
		IsOnline:           p.IsOnline,
		CurrentLatitude:    p.CurrentLatitude,
		CurrentLongitude:   p.CurrentLongitude,
		Rating:             p.Rating,
		TotalDeliveries:    p.TotalDeliveries,
		TotalReviews:       p.TotalReviews,
		CreatedAt:          p.CreatedAt,
		AgentType:          p.AgentType,
		EmployeeID:         p.EmployeeID,
		MaxConcurrent:      p.MaxConcurrent,
		AcceptanceRate:     p.AcceptanceRate,
		OnTimeRate:         p.OnTimeRate,
		CSATScore:          p.CSATScore,
		OfferedCount:       p.OfferedCount,
		AcceptedCount:      p.AcceptedCount,
		CompletedOnTime:    p.CompletedOnTime,
		VerificationStatus: p.VerificationStatus,
		RejectionReason:    p.RejectionReason,
		City:               p.City,
		State:              p.State, Timezone: p.Timezone, PayoutCountry: p.PayoutCountry, PaymentProvider: p.PaymentProvider,
		EmergencyContact:    p.EmergencyContact,
		EmergencyPhone:      p.EmergencyPhone,
		VehicleMake:         p.VehicleMake,
		VehicleModel:        p.VehicleModel,
		VehicleYear:         p.VehicleYear,
		VehicleColor:        p.VehicleColor,
		HasDeliveryBoxSpace: p.HasDeliveryBoxSpace,
		PayoutMethod:        p.PayoutMethod,
		OnboardingStep:      p.OnboardingStep,
		OnboardingComplete:  p.OnboardingComplete,
		ReferralCode:        p.ReferralCode,
	}
	if p.User.ID != uuid.Nil {
		resp.Name = p.User.FirstName + " " + p.User.LastName
		resp.Email = p.User.Email
		resp.Phone = p.User.Phone
		resp.Avatar = p.User.Avatar
	}
	if len(p.Documents) > 0 {
		resp.Documents = make([]PartnerDocumentResponse, len(p.Documents))
		for i, doc := range p.Documents {
			resp.Documents[i] = doc.ToResponse()
		}
	}
	return resp
}

// Referral types

type ReferralStatus string

const (
	ReferralPending   ReferralStatus = "pending"
	ReferralCompleted ReferralStatus = "completed"
	ReferralPaid      ReferralStatus = "paid"
	ReferralExpired   ReferralStatus = "expired"
)

type DriverReferral struct {
	ID           uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ReferrerID   uuid.UUID      `gorm:"type:uuid;not null;index" json:"referrerId"`
	RefereeID    uuid.UUID      `gorm:"type:uuid;not null;index" json:"refereeId"`
	ReferralCode string         `gorm:"not null" json:"referralCode"`
	Status       ReferralStatus `gorm:"type:varchar(20);default:'pending'" json:"status"`
	BonusAmount  float64        `gorm:"default:0" json:"bonusAmount"`
	PaidAt       *time.Time     `gorm:"" json:"paidAt,omitempty"`
	ExpiresAt    time.Time      `gorm:"not null" json:"expiresAt"`
	CreatedAt    time.Time      `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt    time.Time      `gorm:"autoUpdateTime" json:"updatedAt"`

	Referrer DeliveryPartner `gorm:"foreignKey:ReferrerID" json:"referrer,omitempty"`
	Referee  DeliveryPartner `gorm:"foreignKey:RefereeID" json:"referee,omitempty"`
}

// BeforeSave mirrors the delivery-partner emergency contact into its encrypted
// companions (#710 P1).
func (d *DeliveryPartner) BeforeSave(*gorm.DB) error {
	d.EmergencyContactEnc = encOf(d.EmergencyContact)
	d.EmergencyPhoneEnc = encOf(d.EmergencyPhone)
	d.EmergencyPhoneBidx = bidxOf(d.EmergencyPhone)
	return nil
}

// BeforeSave mirrors the courier rider identity into its encrypted companions
// (#710 P1). The webhook path writes via a map and is handled separately — see
// services/provider.go.
func (d *Delivery) BeforeSave(*gorm.DB) error {
	d.RiderNameEnc = encOf(d.RiderName)
	d.RiderPhoneEnc = encOf(d.RiderPhone)
	return nil
}
