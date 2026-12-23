package services

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/smithy-go"
)

type sesClient interface {
	SendEmail(context.Context, *sesv2.SendEmailInput, ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}
type sesMailer struct {
	client sesClient
	from   string
}

func newSESMailer(address, name string) (Mailer, error) {
	cfg, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil || cfg.Region == "" {
		return nil, errors.New("SES requires AWS configuration and region")
	}
	from := mail.Address{Name: name, Address: address}
	return &sesMailer{sesv2.NewFromConfig(cfg), from.String()}, nil
}

func (m sesMailer) Send(ctx context.Context, to, subject, body string) error {
	return m.send(ctx, to, subject, body, nil)
}
func (m sesMailer) SendWithAttachment(ctx context.Context, to, subject, body string, a Attachment) error {
	return m.send(ctx, to, subject, body, []types.Attachment{{FileName: &a.Filename, ContentType: &a.ContentType, RawContent: a.Content, ContentTransferEncoding: "BASE64", ContentDisposition: "ATTACHMENT"}})
}
func (m sesMailer) send(ctx context.Context, to, subject, body string, attachments []types.Attachment) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	content := func(s string) *types.Content { return &types.Content{Data: &s, Charset: aws.String("UTF-8")} }
	_, err := m.client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: &m.from, Destination: &types.Destination{ToAddresses: []string{to}},
		Content: &types.EmailContent{Simple: &types.Message{Subject: content(subject), Body: &types.Body{Html: content(body)}, Attachments: attachments}},
	})
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) {
			return fmt.Errorf("SES send failed: %s", apiErr.ErrorCode())
		}
		return errors.New("SES send failed")
	}
	return nil
}
