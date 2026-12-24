package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Only controlled vocabulary can leave Fe3dr. Never send arbitrary menu text.
type MarketQuery struct {
	Dish, City string
	Grams      int
}

func (q MarketQuery) Public() bool {
	return slices.Contains([]string{"chicken curry", "chicken biryani", "veg biryani", "dal tadka", "rajma", "butter chicken", "paneer butter masala", "chole", "dal makhani", "palak paneer", "fish curry", "egg curry"}, q.Dish) &&
		slices.Contains([]string{"pune", "mumbai", "delhi", "new delhi", "bengaluru", "bangalore", "chennai", "kolkata", "hyderabad", "gurugram", "noida", "ahmedabad", "bhubaneswar", "jaipur", "kochi"}, q.City) && q.Grams > 0 && q.Grams <= 10000
}

type Evidence struct {
	Quotes []MarketQuote `json:"quotes"`
	Detail string        `json:"detail,omitempty"`
}
type MarketQuote struct {
	INR    int    `json:"inr"`
	Source string `json:"source"`
}

func quote(q MarketQuery, text string) int {
	text = strings.ToLower(text)
	if !strings.Contains(text, q.City) || strings.Count(text, "₹") != 1 {
		return 0
	}
	pattern := fmt.Sprintf(`\b%s\s*[-:(]?\s*%d\s*(?:g|gm|grams?)\b[\s):–-]{1,8}₹\s*([1-9][0-9]{1,3})(?:$|[\s;])`, regexp.QuoteMeta(q.Dish), q.Grams)
	m := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	price, _ := strconv.Atoi(m[1])
	return price
}

// SearchMarket consumes search snippets only. No arbitrary URLs are followed.
func SearchMarket(ctx context.Context, q MarketQuery) ([]MarketQuote, error) {
	key := os.Getenv("FE3DR_BRAVE_KEY")
	if key == "" || !q.Public() {
		return nil, nil
	}
	params := url.Values{"q": {fmt.Sprintf(`"%s" "%d g" %s menu ₹ (site:swiggy.com OR site:zomato.com)`, q.Dish, q.Grams, q.City)}, "country": {"IN"}, "text_decorations": {"false"}, "count": {"10"}}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.search.brave.com/res/v1/web/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Subscription-Token", key)
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("market search status %d", resp.StatusCode)
	}
	var body struct {
		Web struct {
			Results []struct{ URL, Title, Description string }
		}
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, err
	}
	var out []MarketQuote
	for _, r := range body.Web.Results {
		u, err := url.Parse(r.URL)
		if err != nil || u.Scheme != "https" {
			continue
		}
		host := strings.TrimPrefix(u.Hostname(), "www.")
		if host != "swiggy.com" && host != "zomato.com" {
			continue
		}
		if p := quote(q, r.Title+" "+r.Description); p > 0 {
			v := MarketQuote{p, host}
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out, nil
}

// Reference is optional background, never a claim about the chef's recipe.
// Only a controlled dish name is disclosed. Use Wikipedia's short description,
// never raw HTML, arbitrary result links, or a generated ingredient list.
func Reference(ctx context.Context, q MarketQuery) string {
	if !q.Public() {
		return ""
	}
	params := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "prop": {"description"}, "titles": {q.Dish}, "redirects": {"1"}}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://en.wikipedia.org/w/api.php?"+params.Encode(), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Fe3drMenuCoach/1.0 (https://fe3dr.com)")
	client := http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ""
	}
	var body struct {
		Query struct {
			Pages []struct{ Description string }
		}
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 32768)).Decode(&body) != nil || len(body.Query.Pages) != 1 {
		return ""
	}
	text := body.Query.Pages[0].Description
	if len(text) > 200 || strings.ContainsAny(text, "<>@:/0123456789") || strings.Contains(text, "disambiguation") {
		return ""
	}
	return text
}
