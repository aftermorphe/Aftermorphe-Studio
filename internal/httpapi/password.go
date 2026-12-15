package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
)

// Mailer sends one plain-text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

const resetTTL = 30 * time.Minute

// forgotPassword emails a one-time reset link to the admin. It answers the
// same way whatever email is typed, so it can't be used to find the address.
func (s *server) forgotPassword(w http.ResponseWriter, r *http.Request) {
	if !s.forgotLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many requests. Wait 10 minutes and try again.")
		return
	}
	if s.Mailer == nil || s.PublicURL == "" {
		writeErr(w, http.StatusServiceUnavailable, "Reset emails aren't set up on this server yet. Change ADMIN_PASSWORD in Google Cloud Secret Manager instead.")
		return
	}
	var in struct{ Email string }
	if err := readJSON(w, r, &in, 2<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.EqualFold(strings.TrimSpace(in.Email), s.AdminEmail) {
		cur, err := s.Passwords.Current(r.Context())
		if err == nil {
			// The token goes after # so it never reaches server logs or Referer headers.
			link := s.PublicURL + "/studio/reset#t=" + auth.ResetToken(s.Sessions.Secret, s.AdminEmail, cur.FP, resetTTL)
			go func() { // send in the background: response time doesn't depend on the email
				ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 45*time.Second)
				defer cancel()
				body := "Someone asked to reset the password for Aftermorphe Studio.\n\n" +
					"To choose a new password, open this link within 30 minutes:\n" + link + "\n\n" +
					"The link works once. If you didn't ask for this, ignore this email: your password stays the same.\n"
				if err := s.Mailer.Send(ctx, s.AdminEmail, "Reset your Aftermorphe Studio password", body); err != nil {
					s.Log.Error("reset email", "err", err)
				} else {
					s.Log.Info("reset email sent")
				}
			}()
		} else {
			s.Log.Error("password store", "err", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "If that's the admin email, a reset link is on its way. Check your inbox (and spam) in a minute."})
}

// resetPassword sets a new password from an emailed link and signs the admin in.
func (s *server) resetPassword(w http.ResponseWriter, r *http.Request) {
	if !s.resetLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
		return
	}
	var in struct{ Token, Password string }
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := s.Passwords.Current(r.Context())
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "Couldn't reach the password store. Try again shortly.")
		return
	}
	if _, ok := auth.VerifyReset(s.Sessions.Secret, in.Token, cur.FP); !ok {
		writeErr(w, http.StatusBadRequest, "This reset link has expired or was already used. Ask for a new one.")
		return
	}
	s.savePassword(w, r, in.Password)
}

// changePassword lets the signed-in admin pick a new password.
func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	if !s.loginLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
		return
	}
	var in struct{ Current, New string }
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := s.Passwords.Current(r.Context())
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "Couldn't reach the password store. Try again shortly.")
		return
	}
	if !auth.CheckPassword(in.Current, cur.Hash) {
		writeErr(w, http.StatusBadRequest, "Your current password isn't right.")
		return
	}
	s.savePassword(w, r, in.New)
}

func (s *server) savePassword(w http.ResponseWriter, r *http.Request, pw string) {
	h, err := auth.HashPassword(pw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Use a password of at least 12 characters.")
		return
	}
	if err := s.Passwords.Set(r.Context(), h); err != nil {
		s.Log.Error("saving password", "err", err)
		writeErr(w, http.StatusBadGateway, "Couldn't save the new password to Google Cloud. Nothing changed; try again.")
		return
	}
	cur, err := s.Passwords.Current(r.Context())
	if err == nil {
		s.Sessions.Issue(w, s.AdminEmail, cur.FP) // this browser stays signed in; every other session is signed out
	}
	s.Log.Info("admin password changed")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
