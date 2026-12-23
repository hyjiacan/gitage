package service

import (
	"strings"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// AdminSessionView describes an active session for the admin console.
type AdminSessionView struct {
	ID          string `json:"id"`
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	IP          string `json:"ip"`
	UserAgent   string `json:"userAgent"`
	CreatedAt   string `json:"createdAt"`
	ExpiresAt   string `json:"expiresAt"`
	Current     bool   `json:"current"`
}

// ListSessions lists all active sessions (optionally filtered by userID).
// currentHash is the caller's session ID hash (marked as current).
func (a *AdminService) ListSessions(userID, currentHash string) ([]AdminSessionView, error) {
	sessions, err := a.Store.ListAllSessions(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	out := make([]AdminSessionView, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, AdminSessionView{
			ID:          platform.SessionPublicID(s.IDHash),
			UserID:      s.UserID,
			Username:    s.Username,
			DisplayName: s.DisplayName,
			IP:          s.IP,
			UserAgent:   s.UserAgent,
			CreatedAt:   model.TimeToString(s.CreatedAt),
			ExpiresAt:   model.TimeToString(s.ExpiresAt),
			Current:     currentHash != "" && s.IDHash == currentHash,
		})
	}
	return out, nil
}

// RevokeSession force-logs-out one session by its public ID.
func (a *AdminService) RevokeSession(actor *model.User, ip, publicID string) error {
	publicID = strings.TrimSpace(publicID)
	if publicID == "" {
		return model.ErrNotFound("会话不存在")
	}
	sessions, err := a.Store.ListAllSessions("")
	if err != nil {
		return err
	}
	for _, s := range sessions {
		if platform.SessionPublicID(s.IDHash) == publicID {
			if err := a.Store.DeleteSession(s.IDHash); err != nil {
				return err
			}
			actorID, actorName := actorOf(actor)
			writeAudit(a.Store, actorID, actorName, "session.revoke", publicID, "success", ip, "user="+s.Username)
			a.Log.ForComponent(componentAuth).Info("会话已撤销",
				"event", "auth.session.revoke",
				"actorId", actorID,
				"actor", actorName,
				"sessionId", publicID,
				"userId", s.UserID,
				"username", s.Username,
				"ip", ip,
			)
			return nil
		}
	}
	return model.ErrNotFound("会话不存在或已失效")
}

// RevokeUserSessions force-logs-out all sessions of a user (exceptHash optional).
// Returns the number of deleted sessions.
func (a *AdminService) RevokeUserSessions(actor *model.User, ip, userID, exceptHash string) (int, error) {
	u, err := a.Store.GetUser(userID)
	if err != nil {
		return 0, err
	}
	if u == nil {
		return 0, model.ErrNotFound("用户不存在")
	}
	sessions, err := a.Store.ListSessionsByUser(userID)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, s := range sessions {
		if exceptHash != "" && s.IDHash == exceptHash {
			continue
		}
		if err := a.Store.DeleteSession(s.IDHash); err == nil {
			deleted++
		}
	}
	actorID, actorName := actorOf(actor)
	writeAudit(a.Store, actorID, actorName, "session.revoke_user", u.ID, "success", ip, "username="+u.Username)
	a.Log.ForComponent(componentAuth).Info("用户会话已全部撤销",
		"event", "auth.session.revoke_user",
		"actorId", actorID,
		"actor", actorName,
		"userId", u.ID,
		"username", u.Username,
		"revoked", deleted,
		"ip", ip,
	)
	return deleted, nil
}
