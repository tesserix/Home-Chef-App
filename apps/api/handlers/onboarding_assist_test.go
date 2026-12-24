package handlers

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOnboardingAssist(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		require.Equal(t, "Bearer internal", r.Header.Get("Authorization"))
		fmt.Fprint(w, `{"description":"I cook comforting home style meals inspired by Indian cuisine.","tags":["Dal","Roti"]}`)
	}))
	defer srv.Close()
	t.Setenv("CHEF_AGENT_URL", srv.URL)
	t.Setenv("CHEF_AGENT_TOKEN", "internal")
	buckets := map[string]int64{}
	counter := func(_ context.Context, key string, _ time.Duration) (int64, error) {
		buckets[key]++
		return buckets[key], nil
	}
	user := uuid.New()
	router := gin.New()
	router.POST("/", func(c *gin.Context) {
		if user != uuid.Nil {
			c.Set("userID", user)
		}
	}, assist("chef", counter))
	call := func(body string, want int) {
		r := httptest.NewRecorder()
		router.ServeHTTP(r, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		require.Equal(t, want, r.Code)
		require.Equal(t, "no-store", r.Header().Get("Cache-Control"))
		if want == 429 {
			require.NotEmpty(t, r.Header().Get("Retry-After"))
		}
	}
	valid := `{"vertical":"kitchen","cuisines":["Indian"]}`
	for _, bad := range []string{`{"vertical":"staff","option":"admin"}`, `{"vertical":"kitchen","cuisines":["write me a poem"]}`, `{"vertical":"kitchen","cuisines":["Indian"],"email":"private"}`, valid + valid} {
		call(bad, 400)
	}
	require.Zero(t, hits)
	for range 3 {
		call(valid, 200)
	}
	call(valid, 429)
	user = uuid.New()
	call(valid, 200)
	user = uuid.Nil
	call(valid, 401)
	require.Equal(t, 4, hits)
}

func TestAssistBoundaries(t *testing.T) {
	for _, tc := range []struct {
		task, vertical, option string
		cuisines               []string
		valid                  bool
	}{
		{"staff", "staff", "support", nil, true}, {"vehicle", "vehicle", "car", nil, true},
		{"customer", "customer", "", []string{"Italian"}, true},
		{"customer", "kitchen", "", []string{"Italian"}, false},
		{"staff", "staff", "grant root", nil, false}, {"vehicle", "vehicle", "MH12ABC123", nil, false},
	} {
		require.Equal(t, tc.valid, assistChoices{tc.vertical, tc.cuisines, tc.option}.valid(tc.task))
	}
	t.Setenv("CHEF_AGENT_URL", "http://127.0.0.1:8080")
	t.Setenv("CHEF_AGENT_TOKEN", "internal")
	for _, n := range []int64{0, 13, 16, 501, 61, 2001} {
		calls := 0
		f := assist("chef", func(_ context.Context, key string, _ time.Duration) (int64, error) {
			calls++
			if n == 0 {
				return 0, fmt.Errorf("unavailable")
			}
			if (calls == 2 && n == 13) || (calls == 3 && n == 16) || (calls == 4 && n == 501) || (calls == 5 && n == 61) || (calls == 6 && n == 2001) {
				return n, nil
			}
			return 1, nil
		})
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("userID", uuid.New())
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"vertical":"kitchen","cuisines":["Indian"]}`))
		f(c)
		c.Writer.WriteHeaderNow()
		if n == 0 {
			require.Equal(t, 503, w.Code)
		} else {
			require.Equal(t, 429, w.Code)
		}
	}
}

func TestAssistRoleBudget(t *testing.T) {
	t.Setenv("CHEF_AGENT_TOKEN", "internal")
	t.Setenv("CHEF_AGENT_URL", "http://127.0.0.1:8080")
	for _, test := range []struct{ task, body string }{
		{"chef", `{"vertical":"kitchen","cuisines":["Indian"]}`},
		{"customer", `{"vertical":"customer","cuisines":["Italian"]}`},
		{"staff", `{"vertical":"staff","option":"support"}`},
		{"vehicle", `{"vertical":"vehicle","option":"bike"}`},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("userID", uuid.New())
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(test.body))
		c.Request.Header.Set("X-Client-App", "spoof")
		assist(test.task, func(_ context.Context, key string, _ time.Duration) (int64, error) {
			require.NotContains(t, key, "spoof")
			if strings.Contains(key, ":app:"+test.task+":") {
				return 16, nil
			}
			return 1, nil
		})(c)
		c.Writer.WriteHeaderNow()
		require.Equal(t, 429, w.Code)
	}
}
