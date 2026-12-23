package main

import (
	"encoding/json"
	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/homechef/api/internal/mobileversion"
	"net/url"
)

func respond(r events.ALBTargetGroupRequest) events.ALBTargetGroupResponse {
	if r.HTTPMethod != "GET" || r.Path != "/api/v1/mobile/min-version" {
		return events.ALBTargetGroupResponse{StatusCode: 404}
	}
	platform, _ := url.QueryUnescape(r.QueryStringParameters["platform"])
	app, _ := url.QueryUnescape(r.QueryStringParameters["app"])
	code, value := mobileversion.Resolve(platform, app)
	body, _ := json.Marshal(value)
	return events.ALBTargetGroupResponse{StatusCode: code, Body: string(body), Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"}}
}
func handle(r events.ALBTargetGroupRequest) (events.ALBTargetGroupResponse, error) {
	return respond(r), nil
}
func main() { lambda.Start(handle) }
