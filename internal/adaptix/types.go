package adaptix

// LoginRequest is the POST {base}/login request body expected by Adaptix's
// tcLogin handler (AdaptixServer/core/connector/tc_client.go).
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Version  string `json:"version"`
}

// LoginResponse is the successful POST {base}/login response body.
type LoginResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

// RefreshResponse is the successful POST {base}/refresh response body. The
// server only issues a new access token and keeps the refresh token valid.
type RefreshResponse struct {
	AccessToken string `json:"access_token"`
}

// Envelope is Adaptix's standard command response shape. Several endpoints
// return HTTP 200 with {"ok": false, "message": "..."} on logical errors.
type Envelope struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}
