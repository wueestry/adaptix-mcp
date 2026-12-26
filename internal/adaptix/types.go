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

// TaskRecord is a typed completed-task row returned by GET /agent/task/list.
// Its JSON tags mirror Adaptix's TaskListItem struct in
// AdaptixServer/core/server/ts_tasks.go.
type TaskRecord struct {
	TaskType   int    `json:"a_task_type"`
	TaskID     string `json:"a_task_id"`
	AgentID    string `json:"a_id"`
	Client     string `json:"a_client"`
	User       string `json:"a_user"`
	Computer   string `json:"a_computer"`
	CmdLine    string `json:"a_cmdline"`
	StartTime  int64  `json:"a_start_time"`
	FinishTime int64  `json:"a_finish_time"`
	MsgType    int    `json:"a_msg_type"`
	Message    string `json:"a_message"`
	ClearText  string `json:"a_text"`
	Completed  bool   `json:"a_completed"`
}
