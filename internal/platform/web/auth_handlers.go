package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/account"
	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// Cookie names are realm-scoped; staff cookies are additionally path-scoped
// to /staff and SameSite=Strict. In production staff routes also sit on
// separate hostnames (VELIX_STAFF_HOSTS).
func sessionCookieName(realm identity.Realm) string {
	if realm == identity.RealmStaff {
		return "velix_staff_session"
	}
	return "velix_session"
}
func csrfCookieName(realm identity.Realm) string {
	if realm == identity.RealmStaff {
		return "velix_staff_csrf"
	}
	return "velix_csrf"
}

func (s *Server) registerAuthRoutes() {
	// Customer realm.
	s.mux.HandleFunc("POST /api/v1/auth/register", s.handleRegister)
	s.mux.HandleFunc("POST /api/v1/auth/verify-email", s.handleVerifyEmail)
	s.mux.HandleFunc("POST /api/v1/auth/resend-verification", s.handleResendVerification)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.loginHandler(identity.RealmCustomer))
	s.mux.HandleFunc("POST /api/v1/auth/password-reset/request", s.resetRequestHandler(identity.RealmCustomer))
	s.mux.HandleFunc("POST /api/v1/auth/password-reset/confirm", s.handleResetConfirm)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.authed(identity.RealmCustomer, s.handleLogout))
	s.mux.HandleFunc("GET /api/v1/auth/me", s.authed(identity.RealmCustomer, s.handleMe))
	s.mux.HandleFunc("GET /api/v1/auth/sessions", s.authed(identity.RealmCustomer, s.handleListSessions))
	s.mux.HandleFunc("POST /api/v1/auth/sessions/revoke", s.authed(identity.RealmCustomer, s.handleRevokeSession))
	s.mux.HandleFunc("POST /api/v1/auth/step-up", s.authed(identity.RealmCustomer, s.handleStepUp))
	s.mux.HandleFunc("POST /api/v1/auth/mfa/enrol", s.authed(identity.RealmCustomer, s.handleMFAEnrol))
	s.mux.HandleFunc("POST /api/v1/auth/mfa/confirm", s.authed(identity.RealmCustomer, s.handleMFAConfirm))
	s.mux.HandleFunc("POST /api/v1/auth/mfa/disable", s.authed(identity.RealmCustomer, s.requireStepUp(s.handleMFADisable)))

	// Staff realm (separate login, mandatory MFA gate).
	s.mux.HandleFunc("POST /staff/v1/auth/login", s.loginHandler(identity.RealmStaff))
	s.mux.HandleFunc("POST /staff/v1/auth/password-reset/request", s.resetRequestHandler(identity.RealmStaff))
	s.mux.HandleFunc("POST /staff/v1/auth/invite/accept", s.handleInviteAccept)
	s.mux.HandleFunc("POST /staff/v1/auth/password-reset/confirm", s.handleResetConfirm)
	s.mux.HandleFunc("POST /staff/v1/auth/logout", s.authed(identity.RealmStaff, s.handleLogout))
	s.mux.HandleFunc("GET /staff/v1/auth/me", s.authed(identity.RealmStaff, s.handleMe))
	s.mux.HandleFunc("GET /staff/v1/auth/sessions", s.authed(identity.RealmStaff, s.handleListSessions))
	s.mux.HandleFunc("POST /staff/v1/auth/sessions/revoke", s.authed(identity.RealmStaff, s.handleRevokeSession))
	s.mux.HandleFunc("POST /staff/v1/auth/step-up", s.authed(identity.RealmStaff, s.handleStepUp))
	s.mux.HandleFunc("POST /staff/v1/auth/mfa/enrol", s.authed(identity.RealmStaff, s.handleMFAEnrol))
	s.mux.HandleFunc("POST /staff/v1/auth/mfa/confirm", s.authed(identity.RealmStaff, s.handleMFAConfirm))

	// Permission-gated staff surfaces (default-deny; CS cannot reach admin
	// or financial mutations).
	s.mux.HandleFunc("GET /staff/v1/admin/users", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermAdminUserRead, s.handleAdminUsers)))
	s.mux.HandleFunc("POST /staff/v1/admin/staff", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermStaffProvision, s.requireStepUp(s.handleProvisionStaff))))
	s.mux.HandleFunc("GET /staff/v1/cs/cases", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermSupportCaseRead, s.handleCSCases)))
}

type authCtx struct {
	Account auth.Account
	Session auth.Session
	// APIKey is set when authenticated via X-Velix-Api-Key (no session).
	APIKey *account.APIKey
}

type ctxKeyAuth struct{}

func authFrom(r *http.Request) authCtx {
	v, _ := r.Context().Value(ctxKeyAuth{}).(authCtx)
	return v
}

// authed authenticates the realm session cookie and, for mutations,
// enforces the double-submit CSRF token.
func (s *Server) authed(realm identity.Realm, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName(realm))
		if err != nil {
			writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "sign in required")
			return
		}
		acc, sess, err := s.auth.Authenticate(r.Context(), realm, cookie.Value)
		if err != nil {
			writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "session invalid or expired")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			csrf := r.Header.Get("X-CSRF-Token")
			if csrf == "" || !bytes.Equal(auth.HashToken(csrf), sess.CSRFHash) {
				writeError(w, idFrom(r), http.StatusForbidden, "csrf_failed", "missing or invalid CSRF token")
				return
			}
		}
		// Staff MFA gate: until TOTP is enabled only me/logout/mfa/step-up
		// and session listing are reachable.
		if realm == identity.RealmStaff && acc.MFARequired && !acc.TOTPEnabled {
			p := r.URL.Path
			allowed := strings.HasSuffix(p, "/auth/me") || strings.HasSuffix(p, "/auth/logout") ||
				strings.Contains(p, "/auth/mfa/") || strings.HasSuffix(p, "/auth/step-up") ||
				strings.HasSuffix(p, "/auth/sessions")
			if !allowed {
				writeError(w, idFrom(r), http.StatusForbidden, "mfa_enrolment_required", "staff MFA enrolment required")
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxKeyAuth{}, authCtx{Account: acc, Session: sess})
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) requirePerm(perm rbac.Permission, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ac := authFrom(r)
		if !s.authorize(ac.Account.Principal(), perm) {
			writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
			return
		}
		next(w, r)
	}
}

func (s *Server) requireStepUp(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ac := authFrom(r)
		if !ac.Session.SteppedUp(time.Now().UTC()) {
			writeError(w, idFrom(r), http.StatusForbidden, "step_up_required", "re-authentication required for this action")
			return
		}
		next(w, r)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "invalid JSON body")
		return false
	}
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) authError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrRateLimited):
		w.Header().Set("Retry-After", "900")
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
	case errors.Is(err, auth.ErrMFARequired):
		writeError(w, idFrom(r), http.StatusUnauthorized, "mfa_required", "MFA code required")
	case errors.Is(err, auth.ErrMFAInvalid):
		writeError(w, idFrom(r), http.StatusUnauthorized, "mfa_invalid", "MFA code invalid")
	case errors.Is(err, auth.ErrMFAUnavailable):
		writeError(w, idFrom(r), http.StatusServiceUnavailable, "mfa_unavailable", "MFA is not configured on this deployment")
	case errors.Is(err, auth.ErrEmailTaken):
		writeError(w, idFrom(r), http.StatusConflict, "email_taken", "email already registered")
	case errors.Is(err, auth.ErrTokenInvalid):
		writeError(w, idFrom(r), http.StatusBadRequest, "token_invalid", "token invalid, expired or already used")
	case errors.Is(err, auth.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, auth.ErrAccountInactive):
		writeError(w, idFrom(r), http.StatusForbidden, "account_inactive", "account is not active")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, idFrom(r), http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
	default:
		s.log.Error("auth handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}

func accountView(acc auth.Account) map[string]any {
	perms := rbac.PermissionsFor(acc.Principal())
	permStrs := make([]string, len(perms))
	for i, p := range perms {
		permStrs[i] = string(p)
	}
	return map[string]any{
		// Customers see/share only the 10-digit public UID; the internal
		// vx_ principal id never leaves the server for customers.
		"uid": acc.DisplayUID(), "realm": acc.Realm, "email": acc.Email,
		"locale": acc.Locale, "timezone": acc.Timezone, "status": acc.Status, "roles": acc.Roles,
		"permissions": permStrs, "mfa_enabled": acc.TOTPEnabled,
		"mfa_required":   acc.MFARequired,
		"email_verified": acc.EmailVerifiedAt != nil,
		"nickname":       acc.Nickname, "avatar_id": acc.AvatarID,
		"created_at": acc.CreatedAt,
	}
}

// resolveCustomerUID resolves customer-supplied UID input. Only the
// 10-digit public UID is accepted; internal vx_ ids are refused so
// they cannot be used for transfers, referral verify or staff lookup.
func (s *Server) resolveCustomerUID(ctx context.Context, publicUID string) (auth.Account, error) {
	if !identity.ValidPublicUID(publicUID) {
		return auth.Account{}, auth.ErrNotFound
	}
	return s.auth.Store.AccountByPublicUID(ctx, publicUID)
}

// maskedCustomerUID masks a customer's public UID given the internal
// principal id stored on records; falls back to generic masking.
func (s *Server) maskedCustomerUID(ctx context.Context, internalUID string) string {
	if acc, err := s.auth.Store.AccountByUID(ctx, identity.RealmCustomer, internalUID); err == nil && acc.PublicUID != "" {
		return identity.MaskPublicUID(acc.PublicUID)
	}
	return maskMiddle(internalUID)
}

func (s *Server) setSessionCookies(w http.ResponseWriter, realm identity.Realm, res auth.LoginResult) {
	path := "/"
	sameSite := http.SameSiteLaxMode
	if realm == identity.RealmStaff {
		path = "/staff"
		sameSite = http.SameSiteStrictMode
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName(realm), Value: res.SessionToken, Path: path,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: sameSite,
		Expires: res.Session.ExpiresAt,
	})
	// CSRF cookie is readable by our own JS for the double-submit header;
	// the server stores only its hash.
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookieName(realm), Value: res.CSRFToken, Path: path,
		HttpOnly: false, Secure: s.cfg.CookieSecure, SameSite: sameSite,
		Expires: res.Session.ExpiresAt,
	})
}

func (s *Server) clearSessionCookies(w http.ResponseWriter, realm identity.Realm) {
	path := "/"
	if realm == identity.RealmStaff {
		path = "/staff"
	}
	for _, name := range []string{sessionCookieName(realm), csrfCookieName(realm)} {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: "", Path: path, HttpOnly: true,
			Secure: s.cfg.CookieSecure, MaxAge: -1,
		})
	}
}

type registerReq struct {
	Email        string `json:"email"`
	Password     string `json:"password"`
	Locale       string `json:"locale"`
	ReferralCode string `json:"referral_code"`
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if !decodeJSON(w, r, &req) {
		return
	}
	locale, ok := requireBodyLocale(w, r, req.Locale, s.cfg.DefaultLocale)
	if !ok {
		return
	}
	// Referral attribution is validated before account creation so an
	// invalid/ineligible code can be corrected and retried; attribution
	// itself is immutable once recorded at signup.
	referralCode := strings.TrimSpace(req.ReferralCode)
	referrerEligible := true
	if referralCode != "" && s.referral != nil {
		owner, err := s.referral.LookupCode(r.Context(), referralCode)
		if err != nil {
			s.referral.LogAbuse(r.Context(), "invalid_code", "", "", referralCode,
				"code not found at signup")
			writeError(w, idFrom(r), http.StatusBadRequest, "referral_code_invalid",
				"referral code not found")
			return
		}
		if acc, err := s.auth.Store.AccountByUID(r.Context(), identity.RealmCustomer, owner.UID); err != nil ||
			acc.Status == "restricted" || acc.Status == "closed" {
			referrerEligible = false
		}
		if s.coverage != nil {
			blockedUser, _ := s.coverage.Blacklisted(r.Context(), "user", owner.UID)
			if blockedUser {
				referrerEligible = false
			}
			if acc, err := s.auth.Store.AccountByUID(r.Context(), identity.RealmCustomer, owner.UID); err == nil {
				blockedEmail, _ := s.coverage.Blacklisted(r.Context(), "email", acc.Email)
				if blockedEmail {
					referrerEligible = false
				}
			}
		}
		if !referrerEligible {
			s.referral.LogAbuse(r.Context(), "referrer_ineligible", "", owner.UID,
				referralCode, "referrer frozen or blacklisted at signup")
			writeError(w, idFrom(r), http.StatusBadRequest, "referral_code_invalid",
				"referral code not eligible")
			return
		}
	}
	res, err := s.auth.Register(r.Context(), req.Email, req.Password, locale)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	attributed := false
	if referralCode != "" && s.referral != nil {
		// A blacklisted referee email gets no attribution (abuse-logged);
		// registration itself proceeds and login stays blacklist-blocked.
		refereeBlocked := false
		if s.coverage != nil {
			refereeBlocked, _ = s.coverage.Blacklisted(r.Context(), "email", res.Account.Email)
		}
		if refereeBlocked {
			s.referral.LogAbuse(r.Context(), "referee_blacklisted", res.Account.UID, "",
				referralCode, "referee email blacklisted at signup")
		} else if _, err := s.referral.Attribute(r.Context(), res.Account.UID,
			referralCode, referrerEligible); err == nil {
			attributed = true
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"account": accountView(res.Account), "email_delivery": res.EmailDelivery,
		"next": "verify_email", "referral_attributed": attributed,
	})
}

func (s *Server) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.auth.VerifyEmail(r.Context(), req.Token); err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "verified"})
}

func (s *Server) handleResendVerification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	delivery := s.auth.ResendVerification(r.Context(), req.Email, clientIP(r))
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "accepted", "email_delivery": delivery})
}

type loginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	MFACode  string `json:"mfa_code"`
}

func (s *Server) loginHandler(realm identity.Realm) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req loginReq
		if !decodeJSON(w, r, &req) {
			return
		}
		rateKey := clientIP(r) + "|" + strings.ToLower(strings.TrimSpace(req.Email))
		res, err := s.auth.LoginWithDevice(r.Context(), realm, req.Email, req.Password, req.MFACode, rateKey,
			auth.ParseDevice(r.UserAgent(), clientIP(r)))
		if err != nil {
			// Own-account login history: record failures only when the
			// account exists (never leak existence in the response).
			if acc, aerr := s.auth.Store.AccountByEmail(r.Context(), realm,
				strings.ToLower(strings.TrimSpace(req.Email))); aerr == nil {
				reason := "invalid_credentials"
				switch {
				case errors.Is(err, auth.ErrMFARequired), errors.Is(err, auth.ErrMFAInvalid):
					reason = "mfa_failed"
				case errors.Is(err, auth.ErrRateLimited):
					reason = "rate_limited"
				case errors.Is(err, auth.ErrAccountInactive):
					reason = "inactive"
				}
				s.account.RecordLoginEvent(r.Context(), acc.UID, string(realm),
					false, reason, clientIP(r), r.UserAgent())
			}
			s.authError(w, r, err)
			return
		}
		if realm == identity.RealmCustomer && s.coverage != nil {
			blockedUser, _ := s.coverage.Blacklisted(r.Context(), "user", res.Account.UID)
			blockedEmail, _ := s.coverage.Blacklisted(r.Context(), "email", res.Account.Email)
			if blockedUser || blockedEmail {
				_ = s.auth.Store.RevokeSession(r.Context(), res.Session.ID, time.Now().UTC())
				s.account.RecordLoginEvent(r.Context(), res.Account.UID, string(realm),
					false, "inactive", clientIP(r), r.UserAgent())
				s.authError(w, r, auth.ErrAccountInactive)
				return
			}
		}
		s.account.RecordLoginEvent(r.Context(), res.Account.UID, string(realm),
			true, "ok", clientIP(r), r.UserAgent())
		s.setSessionCookies(w, realm, res)
		writeJSON(w, http.StatusOK, map[string]any{
			"account": accountView(res.Account), "mfa_enrolment_required": res.MFAEnrolment,
		})
	}
}

func (s *Server) resetRequestHandler(realm identity.Realm) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Email string `json:"email"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		delivery := s.auth.RequestPasswordReset(r.Context(), realm, req.Email, clientIP(r))
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "accepted", "email_delivery": delivery})
	}
}

func (s *Server) handleResetConfirm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.auth.ConfirmPasswordReset(r.Context(), req.Token, req.Password); err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "password_reset", "sessions_revoked": true})
}

func (s *Server) handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.auth.AcceptStaffInvite(r.Context(), req.Token, req.Password); err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "invite_accepted", "next": "staff_login_mfa_enrolment"})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	_ = s.auth.Logout(r.Context(), ac.Session)
	s.clearSessionCookies(w, ac.Session.Realm)
	writeJSON(w, http.StatusOK, map[string]any{"status": "logged_out"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"account": accountView(ac.Account),
		"session": map[string]any{
			"id": ac.Session.ID, "created_at": ac.Session.CreatedAt,
			"expires_at": ac.Session.ExpiresAt, "stepped_up": ac.Session.SteppedUp(time.Now().UTC()),
			"browser": ac.Session.Browser, "os": ac.Session.OS,
			"device_class": ac.Session.DeviceClass, "ip_prefix": ac.Session.IPPrefix,
		},
	})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	sessions, err := s.auth.Store.ListSessions(r.Context(), ac.Session.Realm, ac.Account.UID)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	out := []map[string]any{}
	now := time.Now().UTC()
	for _, sess := range sessions {
		out = append(out, map[string]any{
			"id": sess.ID, "created_at": sess.CreatedAt, "expires_at": sess.ExpiresAt,
			"last_seen_at": sess.LastSeenAt, "active": sess.Active(now),
			"current": sess.ID == ac.Session.ID,
			// Coarse device captured at login; ip_prefix is a masked
			// network prefix, not a location (no geo-IP lookup).
			"browser": sess.Browser, "os": sess.OS,
			"device_class": sess.DeviceClass, "ip_prefix": sess.IPPrefix,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var req struct {
		SessionID string `json:"session_id"`
		Others    bool   `json:"others"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Others {
		if err := s.auth.Store.RevokeSessionsForSubject(r.Context(), ac.Session.Realm, ac.Account.UID, ac.Session.ID, time.Now().UTC()); err != nil {
			s.authError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "other_sessions_revoked"})
		return
	}
	// Only own sessions may be revoked (ownership check).
	sessions, err := s.auth.Store.ListSessions(r.Context(), ac.Session.Realm, ac.Account.UID)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	for _, sess := range sessions {
		if sess.ID == req.SessionID {
			if err := s.auth.Store.RevokeSession(r.Context(), sess.ID, time.Now().UTC()); err != nil {
				s.authError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "session_revoked"})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "session not found")
}

func (s *Server) handleStepUp(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var req struct {
		Password string `json:"password"`
		MFACode  string `json:"mfa_code"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.auth.StepUp(r.Context(), ac.Account, ac.Session, req.Password, req.MFACode); err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "stepped_up"})
}

func (s *Server) handleMFAEnrol(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	secret, otpauth, err := s.auth.EnrolMFA(r.Context(), ac.Account)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"secret": secret, "otpauth_url": otpauth})
}

func (s *Server) handleMFAConfirm(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	// Reload account so pending enrolment state is current.
	acc, err := s.auth.Store.AccountByUID(r.Context(), ac.Account.Realm, ac.Account.UID)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	codes, err := s.auth.ConfirmMFA(r.Context(), acc, req.Code)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "mfa_enabled", "recovery_codes": codes})
}

func (s *Server) handleMFADisable(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var req struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.auth.DisableMFA(r.Context(), ac.Account, req.Code); err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "mfa_disabled"})
}

func (s *Server) handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	customers, err := s.auth.Store.ListAccounts(r.Context(), identity.RealmCustomer, 10000)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	staff, err := s.auth.Store.ListAccounts(r.Context(), identity.RealmStaff, 100)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	status := r.URL.Query().Get("status")
	filter := func(accs []auth.Account) []auth.Account {
		out := []auth.Account{}
		for _, a := range accs {
			if status != "" && a.Status != status {
				continue
			}
			if search != "" && !strings.Contains(strings.ToLower(a.Email+" "+a.UID+" "+a.PublicUID), search) {
				continue
			}
			out = append(out, a)
		}
		return out
	}
	view := func(accs []auth.Account) []map[string]any {
		out := []map[string]any{}
		for _, a := range filter(accs) {
			out = append(out, accountView(a))
		}
		return out
	}
	writeJSON(w, http.StatusOK, map[string]any{"customers": view(customers), "staff": view(staff)})
}

func (s *Server) handleProvisionStaff(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email  string   `json:"email"`
		Roles  []string `json:"roles"`
		Locale string   `json:"locale"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	locale, ok := requireBodyLocale(w, r, req.Locale, s.cfg.DefaultLocale)
	if !ok {
		return
	}
	res, err := s.auth.ProvisionStaff(r.Context(), req.Email, req.Roles, locale)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"account": accountView(res.Account), "email_delivery": res.EmailDelivery,
	})
}

func (s *Server) handleCSCases(w http.ResponseWriter, r *http.Request) {
	// Phase 7: real ticket queue (alias of /staff/v1/cs/tickets).
	s.handleCSQueue(w, r)
}
