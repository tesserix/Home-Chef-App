package services

import (
	"context"
	"errors"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/stretchr/testify/require"
	"testing"
)

type recordingSES struct {
	in  *sesv2.SendEmailInput
	err error
}

func (r *recordingSES) SendEmail(_ context.Context, in *sesv2.SendEmailInput, _ ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error) {
	r.in = in
	return nil, r.err
}
func TestFe3drSES(t *testing.T) {
	c := &recordingSES{}
	m := sesMailer{client: c, from: "Fe3dr <noreply@fe3dr.com>"}
	for pool, label := range map[string]string{"customer": "Customer", "business": "Vendor", "internal": "Admin"} {
		subject, body := signupEmail(pool, "<Alice>")
		require.Contains(t, subject, label)
		require.Contains(t, body, "&lt;Alice&gt;")
		require.NotContains(t, body, "<Alice>")
		require.NoError(t, m.Send(context.Background(), "alice@example.com", subject, body))
		require.Equal(t, []string{"alice@example.com"}, c.in.Destination.ToAddresses)
		require.Equal(t, m.from, *c.in.FromEmailAddress)
		require.Equal(t, body, *c.in.Content.Simple.Body.Html.Data)
	}
	require.NoError(t, m.SendWithAttachment(context.Background(), "alice@example.com", "Invoice", "body", Attachment{"invoice.pdf", "application/pdf", []byte("pdf")}))
	require.Equal(t, []byte("pdf"), c.in.Content.Simple.Attachments[0].RawContent)
	c.err = errors.New("alice@example.com")
	err := m.Send(context.Background(), "alice@example.com", "Hello", "body")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "alice")
}
