package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/stretchr/testify/require"
)

type deleteSpy struct {
	jobQueue
	deleted int
}

func (s *deleteSpy) DeleteMessage(context.Context, *sqs.DeleteMessageInput, ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	s.deleted++
	return &sqs.DeleteMessageOutput{}, nil
}

func TestHandleJobMessage_DeletesOnlyFinishedJobs(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		run        func(context.Context, string) error
		deleted    int
	}{
		{"finished", `{"job":"stale-order"}`, func(context.Context, string) error { return nil }, 1},
		{"failed", `{"job":"nope"}`, func(context.Context, string) error { return errors.New("unknown job") }, 0},
		{"panicked", `{"job":"stale-order"}`, func(context.Context, string) error { panic("boom") }, 0},
		{"unreadable", `not json`, func(context.Context, string) error { return nil }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := &deleteSpy{}
			handleJobMessage(t.Context(), q, "url", types.Message{Body: aws.String(tc.body), ReceiptHandle: aws.String("r")}, tc.run)
			require.Equal(t, tc.deleted, q.deleted)
		})
	}
}

func TestSchedulerJobsMatchTheCronRegistry(t *testing.T) {
	file, err := os.ReadFile("../../../infra/aws/production/jobs.tf")
	require.NoError(t, err)
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^    "([a-z-]+)"\s*=\s*"(rate\([^)]+\))"`).FindAllStringSubmatch(string(file), -1) {
		got[m[1]] = m[2]
	}
	want := map[string]string{}
	for _, j := range cronJobs() {
		n, unit := int(j.interval/time.Minute), "minute"
		if j.interval%(24*time.Hour) == 0 {
			n, unit = int(j.interval/(24*time.Hour)), "day"
		} else if j.interval%time.Hour == 0 {
			n, unit = int(j.interval/time.Hour), "hour"
		}
		if n > 1 {
			unit += "s"
		}
		want[j.name] = fmt.Sprintf("rate(%d %s)", n, unit)
	}
	require.Equal(t, want, got)
}
