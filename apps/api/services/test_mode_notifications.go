package services

import (
	"strings"

	"github.com/homechef/api/models"
)

// testNotificationPrefix marks a notification as belonging to a sandbox order.
const testNotificationPrefix = "[TEST] "

// TagSubjectForMode prefixes test-mode notifications, once.
// They are still sent: recipients are limited to test viewers, kitchen and driver.
func TagSubjectForMode(mode, subject string) string {
	if !models.IsTestMode(mode) || strings.HasPrefix(subject, testNotificationPrefix) {
		return subject
	}
	return testNotificationPrefix + subject
}
