package handlers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/services"
)

type assistChoices struct {
	Vertical string   `json:"vertical"`
	Cuisines []string `json:"cuisines,omitempty"`
	Option   string   `json:"option,omitempty"`
}

var cuisineChoices = strings.Split("Indian|North Indian|South Indian|Chinese|Continental|Bakery|Snacks|Beverages|Other|Thai|Italian|Middle Eastern|Pacific|Bengali|Gujarati|Rajasthani|Punjabi|Mughlai|Kerala|Hyderabadi|Street Food|Maharashtrian|Bihari|Chettinad|Awadhi|Konkani|Andhra|Healthy|Desserts", "|")

func (a assistChoices) valid(task string) bool {
	switch task {
	case "vehicle":
		return a.Vertical == task && len(a.Cuisines) == 0 && slices.Contains([]string{"bike", "scooter", "car", "van"}, a.Option)
	case "staff":
		return a.Vertical == task && len(a.Cuisines) == 0 && slices.Contains([]string{"support", "fleet_manager", "delivery_ops", "admin"}, a.Option)
	case "chef":
		if !slices.Contains([]string{"kitchen", "mixed", "bakery"}, a.Vertical) {
			return false
		}
	case "customer":
		if a.Vertical != task {
			return false
		}
	default:
		return false
	}
	if len(a.Cuisines) == 0 || len(a.Cuisines) > 18 || a.Option != "" {
		return false
	}
	for _, v := range a.Cuisines {
		if !slices.Contains(cuisineChoices, v) {
			return false
		}
	}
	return true
}

func OnboardingAssist(task string) gin.HandlerFunc {
	return assist(task, services.GetRedisClient().IncrAndExpire)
}

type assistCounter func(context.Context, string, time.Duration) (int64, error)

func assist(task string, count assistCounter) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		uid, ok := middleware.GetUserID(c)
		if !ok {
			c.Status(401)
			return
		}
		var input assistChoices
		d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !input.valid(task) {
			c.JSON(400, gin.H{"error": "Invalid choices"})
			return
		}
		endpoint, err := url.Parse(os.Getenv("CHEF_AGENT_URL"))
		token := os.Getenv("CHEF_AGENT_TOKEN")
		if err != nil || endpoint.Host == "" || token == "" || (endpoint.Scheme != "https" && !(endpoint.Scheme == "http" && (endpoint.Hostname() == "127.0.0.1" || endpoint.Hostname() == "localhost"))) {
			c.Status(503)
			return
		}
		// The authenticated route selects the app. Never trust a client-supplied app header.
		mac := hmac.New(sha256.New, []byte(token))
		mac.Write(uid[:])
		userKey := fmt.Sprintf("account:%x", mac.Sum(nil))
		appKey := "app:" + task
		now := time.Now().Unix()
		quota, stop := context.WithTimeout(c.Request.Context(), time.Second)
		defer stop()
		for _, w := range []struct {
			scope          string
			seconds, limit int64
		}{
			{userKey, 60, 3}, {userKey, 86400, 12},
			{appKey, 60, 15}, {appKey, 86400, 500},
			{"global", 60, 60}, {"global", 86400, 2000},
		} {
			key := fmt.Sprintf("assist:v1:%s:%d:%d", w.scope, w.seconds, now/w.seconds)
			n, e := count(quota, key, time.Duration(w.seconds+10)*time.Second)
			if e != nil || n < 1 {
				c.Status(503)
				return
			}
			if n > w.limit {
				wait := w.seconds - now%w.seconds
				c.Header("Retry-After", strconv.FormatInt(wait, 10))
				c.JSON(429, gin.H{"retryAfter": wait})
				return
			}
		}
		body, _ := json.Marshal(input)
		ctx, cancel := context.WithTimeout(c.Request.Context(), 16*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "POST", endpoint.JoinPath("kitchen").String(), bytes.NewReader(body))
		if err != nil {
			c.Status(503)
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := client.Do(req)
		if err != nil {
			c.Status(503)
			return
		}
		defer res.Body.Close()
		var result struct {
			Description string   `json:"description"`
			Tags        []string `json:"tags"`
		}
		if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result) != nil || len(result.Tags) > 4 {
			c.Status(503)
			return
		}
		size := utf8.RuneCountInString(strings.TrimSpace(result.Description))
		if size < 20 || size > 350 || (task == "chef" && size < 50) {
			c.Status(503)
			return
		}
		c.JSON(200, result)
	}
}
