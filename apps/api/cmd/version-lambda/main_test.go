package main

import (
	"context"
	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"strings"
	"testing"
)

func TestPublicGate(t *testing.T) {
	t.Setenv("MIN_VERSION_VENDOR_IOS", "1.2.3")
	req := events.ALBTargetGroupRequest{HTTPMethod: "GET", Path: "/api/v1/mobile/min-version", QueryStringParameters: map[string]string{"app": "vendor", "platform": "ios"}}
	if r := respond(req); r.StatusCode != 200 || !strings.Contains(r.Body, "1.2.3") {
		t.Fatal(r)
	}
	req.QueryStringParameters["platform"] = "bad"
	if respond(req).StatusCode != 400 {
		t.Fatal("invalid OS accepted")
	}
	req.Path = "/bff/api/v1/mobile/min-version"
	if respond(req).StatusCode != 404 {
		t.Fatal("private proxy intercepted")
	}
}

func TestRuntime(t *testing.T) {
	raw, err := lambda.NewHandler(handle).Invoke(context.Background(), []byte(`{"httpMethod":"GET","path":"/api/v1/mobile/min-version","queryStringParameters":{"app":"vendor","platform":"ios"}}`))
	if err != nil || !strings.Contains(string(raw), `"statusCode":200`) {
		t.Fatal(err, string(raw))
	}
}
