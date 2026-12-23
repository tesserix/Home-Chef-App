package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/homechef/api/models"
	"gorm.io/gorm"
)

const signupEmailSubject = "email.signup"

var introductions = map[string]struct{ app, next string }{
	"customer": {"Customer", "Open Fe3dr and finish your profile. Add your delivery address to discover nearby home chefs and choose your first meal."},
	"business": {"Vendor", "Open Fe3dr Vendor to complete your kitchen profile and submit your verification details. Once approved, you can publish your menu and set your availability."},
	"internal": {"Admin", "Open Fe3dr Admin with the same sign-in method to see your assigned tools. If you need additional permissions, contact your team administrator."},
}

func EnqueueSignupEmail(tx *gorm.DB, u models.User, verified bool) error {
	if _, ok := introductions[string(u.AuthPool)]; !ok || !verified || u.Email == "" || os.Getenv("EMAIL_PROVIDER") != "ses" {
		return nil
	}
	id := u.ID.String()
	return enqueueOutbox(tx, signupEmailSubject, "user", id, "welcome-"+id, struct{}{})
}

func signupEmail(pool, first string) (string, string) {
	intro := introductions[pool]
	name := strings.TrimSpace(first)
	if name == "" {
		name = "there"
	}
	subject := "Welcome to Fe3dr " + intro.app
	body := fmt.Sprintf(`<h2>Hi %s,</h2><p>Your Fe3dr %s account is confirmed.</p><h3>Getting started</h3><p>%s</p><p>Thanks for joining us,<br>The Fe3dr team</p><p class="muted">If you didn’t create this account, please contact Fe3dr support. Never share a sign-in code with anyone.</p>`, esc(name), intro.app, intro.next)
	return subject, emailBase(subject, "Your account is confirmed. Here’s how to get started.", body)
}

func (r *OutboxRelay) sendSignupEmail(ctx context.Context, id string) error {
	var u models.User
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return errors.New("signup account lookup failed")
	}
	if _, ok := introductions[string(u.AuthPool)]; !ok || !u.IsActive || u.Email == "" {
		return nil
	}
	m := GetEmailService().mailer
	if m == nil {
		return errors.New("signup mail unavailable")
	}
	subject, body := signupEmail(string(u.AuthPool), u.FirstName)
	return m.Send(ctx, u.Email, subject, body)
}
