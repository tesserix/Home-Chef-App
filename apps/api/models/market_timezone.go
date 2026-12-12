package models

// MarketTimezone stores the supported kitchen-local IANA time zones.
type MarketTimezone struct {
	CountryCode string `gorm:"primaryKey;type:varchar(2)" json:"countryCode"`
	RegionCode  string `gorm:"primaryKey;type:varchar(10)" json:"regionCode"`
	RegionName  string `gorm:"type:text;not null" json:"regionName"`
	Timezone    string `gorm:"type:varchar(64);not null" json:"timezone"`
}
