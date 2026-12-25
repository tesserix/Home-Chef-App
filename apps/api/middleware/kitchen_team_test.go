package middleware

import "testing"

func TestKitchenTeamLeastPrivilege(t *testing.T) {
	for _, path := range []string{"/api/v1/chef/orders", "/api/v1/chef/orders/:orderId/status", "/api/v1/chef/menu/items", "/api/v1/chef/onboarding/status"} {
		if !kitchenAllowed("chef", path) {
			t.Errorf("chef denied %s", path)
		}
	}
	for _, path := range []string{"/api/v1/chef/earnings", "/api/v1/chef/profile", "/api/v1/chef/orders/:orderId/refund", "/api/v1/chef/documents", "/api/v1/chef/unknown"} {
		if kitchenAllowed("chef", path) || kitchenAllowed("admin", path) || !kitchenAllowed("owner", path) {
			t.Errorf("wrong permissions for %s", path)
		}
	}
}

func TestKitchenTeamNotificationIsolation(t *testing.T) {
	if !kitchenAllowed("chef", "/api/v1/chef/team/activity") {
		t.Fatal("team members need scoped order alerts")
	}
	if kitchenAllowed("chef", "/api/v1/chef/notification-preferences") {
		t.Fatal("kitchen settings require an owner")
	}
}
