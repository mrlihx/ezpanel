package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	maxExecCommandBytes = 8192
	maxExecOutputBytes  = 256 * 1024
	maxBatchExecNodes   = 50
)

type execOutput struct {
	ExitCode   int    `json:"exitCode"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMs int64  `json:"durationMs"`
	Truncated  bool   `json:"truncated,omitempty"`
	TimedOut   bool   `json:"timedOut,omitempty"`
}

type batchExecResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Success    bool   `json:"success"`
	ExitCode   int    `json:"exitCode"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMs int64  `json:"durationMs"`
	Truncated  bool   `json:"truncated,omitempty"`
	TimedOut   bool   `json:"timedOut,omitempty"`
	Error      string `json:"error,omitempty"`
}

func truncateOutput(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	return s[:maxBytes], true
}

func executeShellCommand(ctx context.Context, command string, timeoutSeconds int) (execOutput, error) {
	shPath, err := executor.LookPath("sh")
	if err != nil {
		shPath = "/bin/sh"
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 30
	}
	if timeoutSeconds > 300 {
		timeoutSeconds = 300
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	started := time.Now()
	res, err := executor.Run(ctx, timeout, shPath, "-c", command)
	durationMs := time.Since(started).Milliseconds()

	stdout, truncOut := truncateOutput(res.Stdout, maxExecOutputBytes)
	stderr, truncErr := truncateOutput(res.Stderr, maxExecOutputBytes)
	timedOut := errors.Is(err, context.DeadlineExceeded)
	if timedOut && res.ExitCode == 0 {
		res.ExitCode = 124
	}
	return execOutput{
		ExitCode:   res.ExitCode,
		Stdout:     stdout,
		Stderr:     stderr,
		DurationMs: durationMs,
		Truncated:  res.Truncated || truncOut || truncErr,
		TimedOut:   timedOut,
	}, nil
}

func (m *Module) agentExec(c *gin.Context) {
	session := auth.Current(c)
	if !session.IsNodeProxy && !session.IsAdminSession() {
		response.FailEvent(c, response.Forbidden, "api.please_use_the_administrator_account_login_panel")
		return
	}
	var in struct {
		Command        string `json:"command"`
		TimeoutSeconds int    `json:"timeoutSeconds"`
	}
	if !response.Bind(c, &in) {
		return
	}
	cmd := strings.TrimSpace(in.Command)
	if cmd == "" || len(cmd) > maxExecCommandBytes {
		response.FailEvent(c, response.Invalid, "error.node_exec_command_invalid")
		return
	}
	out, err := executeShellCommand(c.Request.Context(), cmd, in.TimeoutSeconds)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	c.Set("panel.auditName", "node-agent-exec")
	response.OK(c, out)
}

func (m *Module) execRemoteNode(ctx context.Context, n Node, token, command string, timeoutSeconds int, acceptLang string) (execOutput, error) {
	tr, _, err := m.pool.get(n.TLSMode, n.CertFingerprint)
	if err != nil {
		return execOutput{}, err
	}
	reqTimeout := time.Duration(timeoutSeconds+8) * time.Second
	reqCtx, cancel := context.WithTimeout(ctx, reqTimeout)
	defer cancel()

	bodyBytes, _ := json.Marshal(map[string]any{
		"command":        command,
		"timeoutSeconds": timeoutSeconds,
	})
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, n.Endpoint+"/api/node-agent/exec", bytes.NewReader(bodyBytes))
	if err != nil {
		return execOutput{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Panel-Node-Proxy", "1")
	req.Header.Set("X-Panel-Request", "1")
	if acceptLang != "" {
		req.Header.Set("Accept-Language", acceptLang)
	}
	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return execOutput{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return execOutput{}, err
	}
	var env struct {
		Code int        `json:"code"`
		Msg  string     `json:"msg"`
		Data execOutput `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return execOutput{}, localize.Error("error.node_invalid_response")
	}
	if resp.StatusCode != http.StatusOK || env.Code != 0 {
		if env.Msg != "" {
			return execOutput{}, errors.New(env.Msg)
		}
		return execOutput{}, localize.Error("error.node_invalid_response")
	}
	return env.Data, nil
}

func (m *Module) batchExec(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var in struct {
		NodeIDs        []string `json:"nodeIds"`
		Command        string   `json:"command"`
		TimeoutSeconds int      `json:"timeoutSeconds"`
	}
	if !response.Bind(c, &in) {
		return
	}
	cmd := strings.TrimSpace(in.Command)
	if cmd == "" || len(cmd) > maxExecCommandBytes {
		response.FailEvent(c, response.Invalid, "error.node_exec_command_invalid")
		return
	}
	timeoutSeconds := in.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 30
	}
	if timeoutSeconds > 300 {
		timeoutSeconds = 300
	}

	targetIDs := make([]string, 0, len(in.NodeIDs))
	for _, id := range in.NodeIDs {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(targetIDs, id) {
			targetIDs = append(targetIDs, id)
		}
	}
	if len(targetIDs) == 0 || len(targetIDs) > maxBatchExecNodes {
		response.FailEvent(c, response.Invalid, "error.node_exec_targets_invalid")
		return
	}

	includeLocal := slices.Contains(targetIDs, localNodeID)
	var remoteIDs []string
	for _, id := range targetIDs {
		if id != localNodeID {
			remoteIDs = append(remoteIDs, id)
		}
	}

	nodeMap := make(map[string]Node)
	if len(remoteIDs) > 0 && m.db != nil {
		var rows []Node
		if err := m.db.Where("id IN ?", remoteIDs).Find(&rows).Error; err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		for _, r := range rows {
			nodeMap[r.ID] = r
		}
	}

	locale := localize.FromRequest(c.Request)
	acceptLang := c.GetHeader("Accept-Language")
	aesKey := m.cfg.Current().AESKey
	localName := m.suggestedNodeName()

	results := make([]batchExecResult, len(targetIDs))
	sem := make(chan struct{}, probeConcurrency)
	var wg sync.WaitGroup

	for idx, id := range targetIDs {
		wg.Add(1)
		go func(i int, targetID string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			if targetID == localNodeID && includeLocal {
				out, err := executeShellCommand(c.Request.Context(), cmd, timeoutSeconds)
				if err != nil {
					results[i] = batchExecResult{
						ID:       localNodeID,
						Name:     localName,
						Success:  false,
						ExitCode: -1,
						Error:    response.Summary(locale.RenderError(err)),
					}
					return
				}
				results[i] = batchExecResult{
					ID:         localNodeID,
					Name:       localName,
					Success:    out.ExitCode == 0 && !out.TimedOut,
					ExitCode:   out.ExitCode,
					Stdout:     out.Stdout,
					Stderr:     out.Stderr,
					DurationMs: out.DurationMs,
					Truncated:  out.Truncated,
					TimedOut:   out.TimedOut,
				}
				return
			}

			n, ok := nodeMap[targetID]
			if !ok {
				results[i] = batchExecResult{
					ID:       targetID,
					Name:     targetID,
					Success:  false,
					ExitCode: -1,
					Error:    locale.Render(localize.New("api.node_not_found")),
				}
				return
			}
			token, decErr := store.Decrypt(aesKey, n.TokenEnc)
			if decErr != nil {
				results[i] = batchExecResult{
					ID:       n.ID,
					Name:     n.Name,
					Success:  false,
					ExitCode: -1,
					Error:    locale.Render(localize.New("error.node_token_decrypt_failed")),
				}
				return
			}
			out, err := m.execRemoteNode(c.Request.Context(), n, token, cmd, timeoutSeconds, acceptLang)
			if err != nil {
				errMsg := response.Summary(locale.RenderError(err))
				if errMsg == "" {
					errMsg = response.Summary(err.Error())
				}
				results[i] = batchExecResult{
					ID:       n.ID,
					Name:     n.Name,
					Success:  false,
					ExitCode: -1,
					Error:    errMsg,
				}
				return
			}
			results[i] = batchExecResult{
				ID:         n.ID,
				Name:       n.Name,
				Success:    out.ExitCode == 0 && !out.TimedOut,
				ExitCode:   out.ExitCode,
				Stdout:     out.Stdout,
				Stderr:     out.Stderr,
				DurationMs: out.DurationMs,
				Truncated:  out.Truncated,
				TimedOut:   out.TimedOut,
			}
		}(idx, id)
	}
	wg.Wait()

	c.Set("panel.auditName", "batch-exec")
	response.OK(c, gin.H{"results": results})
}
