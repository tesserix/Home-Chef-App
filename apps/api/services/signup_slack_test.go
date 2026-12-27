package services

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type signupTransport func(*http.Request) (*http.Response, error)

func (fn signupTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func TestSlackSignupDelivery(t *testing.T) {
	const hook = "https://hooks.slack.com/services/fixture/only/private"
	id := uuid.New()
	raw := []byte(`{"id":"` + id.String() + `","pool":"internal","when":"2026-12-23T09:00:00Z"}`)
	calls := 0
	tr := signupTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		for _, text := range []string{":tada:", "New Fe3dr signup", "Admin", "Signed up (UTC)", "2026-12-23T09:00:00Z", id.String(), "6851064571"} {
			require.Contains(t, string(body), text)
		}
		require.Equal(t, http.MethodPost, r.Method)
		if calls == 1 {
			return nil, errors.New(hook)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	err := postSignup(context.Background(), hook, raw, tr)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private")
	require.NoError(t, postSignup(context.Background(), hook, raw, tr))
	for _, url := range []string{"https://hooks.slack.com.evil.example/services/not/real/foo", "http://hooks.slack.com/services/test/a/b", ""} {
		require.Error(t, postSignup(context.Background(), url, raw, tr))
	}
	require.Equal(t, 2, calls)
	for pool, host := range map[string]string{"business": "vendors.fe3dr.com", "delivery": "delivery.fe3dr.com"} {
		require.Contains(t, signupNotice{ID: id, Pool: pool, When: time.Now()}.message(), host)
	}
	require.Contains(t, signupNotice{ID: id, Pool: "customer", When: time.Now()}.message(), "Customer")
}

func TestKitchenNoticeNamesSubmission(t *testing.T) {
	n := signupNotice{ID: uuid.New(), Pool: "business", When: time.Now(), Event: "kitchen_application"}
	require.Contains(t, n.message(), "Kitchen application submitted")
	require.NotContains(t, n.message(), "New Fe3dr signup")
}

func TestVendorSignupDeliveryRequiresApplication(t *testing.T) {
	const hook = "https://hooks.slack.com/services/fixture/only/private"
	calls := 0
	tr := signupTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Contains(t, string(body), "Kitchen application submitted")
		require.NotContains(t, string(body), "New Fe3dr signup")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	notice := signupNotice{ID: uuid.New(), Pool: "business", When: time.Now()}
	deliver := func() error {
		raw, err := json.Marshal(notice)
		require.NoError(t, err)
		return postSignup(context.Background(), hook, raw, tr)
	}
	require.NoError(t, deliver(), "acknowledge a queued legacy login without posting")
	require.Zero(t, calls)
	notice.Event = "kitchen_application"
	require.NoError(t, deliver())
	require.Equal(t, 1, calls)
	notice.Pool = "customer"
	require.Error(t, deliver())
	require.Equal(t, 1, calls)
}
