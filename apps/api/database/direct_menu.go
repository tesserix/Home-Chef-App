package database

import _ "embed"

//go:embed migrations/runtime/202612270003_direct_menu_pricing.sql
var directMenuSettingsSQL string
