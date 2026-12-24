package handlers

import (
	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"testing"
)

func TestIssuePhotosNeverPassThroughForeignURLs(t *testing.T) {
	issues := []models.OrderIssue{{OrderID: uuid.New(), PhotoURLs: []string{"https://other.example.com/private.png", "order_issues/other/file.png"}}}
	signIssuePhotoURLs(t.Context(), issues)
	if len(issues[0].PhotoURLs) != 0 {
		t.Fatal("foreign evidence exposed")
	}
}
