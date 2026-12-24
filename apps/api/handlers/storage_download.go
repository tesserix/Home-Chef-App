package handlers

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

// Only call after resolving the order through a participant-scoped query.
func orderPhotos(c *gin.Context, resp models.OrderResponse, order models.Order) models.OrderResponse {
	resp.ReadyPhotoURL = orderPhoto(c, order, "ready", order.ReadyPhotoURL)
	resp.HandoverPhotoURL = orderPhoto(c, order, "handover", order.HandoverPhotoURL)
	return resp
}

func orderPhoto(c *gin.Context, order models.Order, kind, key string) string {
	if key == "" {
		return ""
	}
	link, err := services.OrderPhotoDownload(c.Request.Context(), fmt.Sprintf("orders/%s/%s", order.ID, kind), key)
	if err != nil {
		return ""
	}
	c.Header("Cache-Control", "private, no-store")
	return link
}

func partnerDocument(c *gin.Context, d models.DeliveryPartnerDocument) models.PartnerDocumentResponse {
	resp := d.ToResponse()
	if d.Type == models.PartnerDocPhoto {
		resp.FileURL = d.FilePath
		return resp
	}
	resp.FileURL, _ = services.PrivateDownload(c.Request.Context(), fmt.Sprintf("delivery-partners/%s/%s", d.PartnerID, d.Type), d.FilePath)
	c.Header("Cache-Control", "private, no-store")
	return resp
}

func partnerDetails(c *gin.Context, partner models.DeliveryPartner) models.DeliveryPartnerDetailResponse {
	resp := partner.ToDetailResponse()
	for i, d := range partner.Documents {
		if d.PartnerID == partner.ID {
			resp.Documents[i] = partnerDocument(c, d)
		}
	}
	return resp
}
