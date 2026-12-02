package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
)

type Claims struct {
	UserID       int64        `json:"userId"`
	Username     string       `json:"username"`
	Nickname     string       `json:"nickname"`
	Role         account.Role `json:"role"`
	Type         string       `json:"type"`
	TokenVersion int64        `json:"tv"`
	jwt.RegisteredClaims
}

type Service struct {
	accountService *account.Service
	config         Config
	auditRecorder  audit.Recorder
}

type UpdateProfileRequest struct {
	Nickname        *string `json:"nickname,omitempty"`
	CurrentPassword *string `json:"currentPassword,omitempty"`
	NewPassword     *string `json:"newPassword,omitempty"`
}

func NewService(accountService *account.Service, config Config) *Service {
	return &Service{
		accountService: accountService,
		config:         config,
	}
}

func (s *Service) SetAuditRecorder(recorder audit.Recorder) {
	s.auditRecorder = recorder
}

func (s *Service) RecordBestEffort(r *http.Request, event audit.Event) {
	if s.auditRecorder == nil {
		return
	}
	if event.Actor == "" {
		event.Actor = strings.TrimSpace(r.Header.Get("X-Cohesion-Actor"))
	}
	if event.RequestID == "" {
		event.RequestID = strings.TrimSpace(r.Header.Get("X-Request-Id"))
	}
	s.auditRecorder.RecordBestEffort(event)
}

func (s *Service) Login(ctx context.Context, username, password string) (*TokenPair, *account.User, error) {
	needsSetup, err := s.accountService.NeedsBootstrap(ctx)
	if err != nil {
		return nil, nil, err
	}
	if needsSetup {
		return nil, nil, ErrSetupRequired
	}

	user, err := s.accountService.AuthenticateUser(ctx, username, password)
	if err != nil {
		return nil, nil, err
	}
	if user == nil {
		return nil, nil, ErrInvalidCredentials
	}

	tokenPair, err := s.IssueTokenPair(user)
	if err != nil {
		return nil, nil, err
	}

	return tokenPair, user, nil
}

func (s *Service) Logout(ctx context.Context, accessToken, refreshToken string) (*account.User, error) {
	for _, candidate := range []struct{ token, kind string }{{accessToken, "access"}, {refreshToken, "refresh"}} {
		if candidate.token == "" {
			continue
		}
		claims, err := s.ParseToken(candidate.token, candidate.kind)
		if err != nil {
			continue
		}
		user, err := s.resolveCurrentUserFromClaims(ctx, claims)
		if errors.Is(err, ErrInvalidToken) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return user, s.accountService.RevokeSessions(ctx, user.ID, user.TokenVersion)
	}
	return nil, nil
}

func (s *Service) Refresh(ctx context.Context, refreshToken string) (*TokenPair, *account.User, error) {
	user, err := s.refreshUser(ctx, refreshToken)
	if err != nil {
		return nil, nil, err
	}

	tokenPair, err := s.IssueTokenPair(user)
	if err != nil {
		return nil, nil, err
	}

	return tokenPair, user, nil
}

func (s *Service) refreshUser(ctx context.Context, refreshToken string) (*account.User, error) {
	claims, err := s.ParseToken(refreshToken, "refresh")
	if err != nil {
		return nil, ErrInvalidToken
	}
	user, err := s.resolveCurrentUserFromClaims(ctx, claims)
	if err != nil {
		return nil, ErrInvalidToken
	}
	return user, nil
}

func (s *Service) UpdateCurrentUser(ctx context.Context, claims *Claims, req *UpdateProfileRequest) (*account.User, error) {
	if claims == nil {
		return nil, ErrInvalidToken
	}
	if req == nil {
		return nil, errors.New("request is required")
	}

	currentUser, err := s.resolveCurrentUserFromClaims(ctx, claims)
	if err != nil {
		return nil, err
	}

	updateReq := &account.UpdateUserRequest{ExpectedTokenVersion: &currentUser.TokenVersion}
	hasChanges := false

	if req.Nickname != nil {
		trimmedNickname := strings.TrimSpace(*req.Nickname)
		if trimmedNickname == "" {
			return nil, errors.New("nickname is required")
		}
		updateReq.Nickname = &trimmedNickname
		hasChanges = true
	}

	if req.CurrentPassword != nil && req.NewPassword == nil {
		return nil, errors.New("new password is required")
	}

	if req.NewPassword != nil {
		if req.CurrentPassword == nil || strings.TrimSpace(*req.CurrentPassword) == "" {
			return nil, errors.New("current password is required")
		}
		authed, err := s.accountService.AuthenticateUser(ctx, currentUser.Username, *req.CurrentPassword)
		if err != nil {
			return nil, err
		}
		if authed == nil {
			return nil, errors.New("current password is incorrect")
		}
		if authed.ID != currentUser.ID || authed.TokenVersion != currentUser.TokenVersion {
			return nil, ErrInvalidToken
		}

		if err := account.ValidateNewPassword(*req.NewPassword); err != nil {
			return nil, err
		}

		newPassword := *req.NewPassword
		updateReq.Password = &newPassword
		hasChanges = true
	}

	if !hasChanges {
		return currentUser, nil
	}

	user, err := s.accountService.UpdateUser(ctx, currentUser.ID, updateReq)
	if errors.Is(err, account.ErrSessionRevoked) {
		return nil, ErrInvalidToken
	}
	return user, err
}

func (s *Service) resolveCurrentUserFromClaims(ctx context.Context, claims *Claims) (*account.User, error) {
	user, err := s.accountService.GetUserByID(ctx, claims.UserID)
	if err != nil {
		if !errors.Is(err, account.ErrUserNotFound) {
			return nil, err
		}
		return nil, ErrInvalidToken
	}
	if claims.TokenVersion != user.TokenVersion {
		return nil, ErrInvalidToken
	}

	// Subject/username mismatch means token owner and current DB user are different.
	if claims.Subject != "" && !strings.EqualFold(claims.Subject, user.Username) {
		return nil, ErrInvalidToken
	}
	if claims.Username != "" && !strings.EqualFold(claims.Username, user.Username) {
		return nil, ErrInvalidToken
	}

	// If issued-at exists and user was created later, treat as invalid token.
	if claims.IssuedAt != nil && user.CreatedAt.Unix() > claims.IssuedAt.Time.Unix() {
		return nil, ErrInvalidToken
	}

	return user, nil
}

func (s *Service) IssueTokenPair(user *account.User) (*TokenPair, error) {
	access, err := s.signToken(user, "access", s.config.AccessTokenTTL)
	if err != nil {
		return nil, err
	}
	refresh, err := s.signToken(user, "refresh", s.config.RefreshTTL)
	if err != nil {
		return nil, err
	}
	return &TokenPair{
		AccessToken:  access,
		RefreshToken: refresh,
	}, nil
}

func (s *Service) ParseToken(tokenString string, expectedType string) (*Claims, error) {
	claims, err := s.parseToken(tokenString, expectedType)
	if err != nil {
		return nil, ErrInvalidToken
	}
	return claims, nil
}

func (s *Service) parseToken(tokenString string, expectedType string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return []byte(s.config.Secret), nil
	})
	if token == nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || claims.Type != expectedType {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, ErrInvalidToken
	}
	return claims, nil
}

func (s *Service) signToken(user *account.User, tokenType string, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID:       user.ID,
		Username:     user.Username,
		Nickname:     user.Nickname,
		Role:         user.Role,
		Type:         tokenType,
		TokenVersion: user.TokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.config.Issuer,
			Subject:   user.Username,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signedToken, err := token.SignedString([]byte(s.config.Secret))
	if err != nil {
		return "", errors.New("failed to sign token")
	}
	return signedToken, nil
}
