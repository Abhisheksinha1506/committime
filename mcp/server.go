package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Abhisheksinha1506/committime/vcs"
)

const ProtocolVersion = "2024-11-05"

// Server implements a minimal stdio MCP JSON-RPC 2.0 server for Timeglass.
type Server struct {
	Endpoint string
	Version  string
	HTTP     *http.Client
}

// NewServer creates an MCP server targeting the given glass-daemon HTTP endpoint.
func NewServer(endpoint, version string) *Server {
	if endpoint == "" {
		endpoint = "http://127.0.0.1:3838"
	}
	if version == "" {
		version = "0.6.0"
	}
	return &Server{
		Endpoint: strings.TrimRight(endpoint, "/"),
		Version:  version,
		HTTP:     &http.Client{Timeout: 5 * time.Second},
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDef struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type daemonTimer struct {
	Failed    string        `json:"failed"`
	Paused    bool          `json:"paused"`
	Dir       string        `json:"conf_path"`
	Latency   time.Duration `json:"latency"`
	Timeout   time.Duration `json:"timeout"`
	MBU       time.Duration `json:"mbu"`
	Time      time.Duration `json:"time"`
	HumanTime time.Duration `json:"human_time"`
	AITime    time.Duration `json:"ai_time"`
	Source    string        `json:"source,omitempty"`
}

// Serve reads newline-delimited JSON-RPC 2.0 requests from in and writes responses to out.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}

		resp := s.handle(req)
		// Notifications have no ID and expect no response.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}

	return scanner.Err()
}

func (s *Server) handle(req rpcRequest) rpcResponse {
	resp := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
	}

	switch req.Method {
	case "initialize":
		resp.Result = map[string]interface{}{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]interface{}{
				"tools": map[string]interface{}{},
			},
			"serverInfo": map[string]interface{}{
				"name":    "timeglass",
				"version": s.Version,
			},
		}
	case "notifications/initialized":
		return resp
	case "ping":
		resp.Result = map[string]interface{}{}
	case "tools/list":
		resp.Result = map[string]interface{}{
			"tools": s.tools(),
		}
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
			return resp
		}
		resp.Result = s.callTool(params.Name, params.Arguments)
	default:
		resp.Error = &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}

	return resp
}

func (s *Server) tools() []toolDef {
	return []toolDef{
		{
			Name:        "timer_status",
			Description: "Get the current timer status and total/human/ai durations for a repository.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"dir": map[string]interface{}{
						"type":        "string",
						"description": "Repository root path (defaults to current working directory).",
					},
				},
			},
		},
		{
			Name:        "list_projects",
			Description: "List all repositories currently tracked by the Timeglass daemon.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "timer_control",
			Description: "Start, pause, or reset the Timeglass timer for a repository.",
			InputSchema: map[string]interface{}{
				"type":     "object",
				"required": []string{"action"},
				"properties": map[string]interface{}{
					"action": map[string]interface{}{
						"type": "string",
						"enum": []string{"start", "pause", "reset"},
					},
					"dir": map[string]interface{}{
						"type":        "string",
						"description": "Repository root path (defaults to current working directory).",
					},
					"source": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"human", "ai"},
						"description": "Optional attribution source when starting a timer.",
					},
				},
			},
		},
		{
			Name:        "sum_commits",
			Description: "Sum tracked total, human, and ai time across a git commit range or list of commits.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"range": map[string]interface{}{
						"type":        "string",
						"description": "Git revision range (e.g. HEAD~5..HEAD).",
					},
					"commits": map[string]interface{}{
						"type":        "array",
						"items":       map[string]interface{}{"type": "string"},
						"description": "Explicit list of commit hashes or refs.",
					},
					"dir": map[string]interface{}{
						"type":        "string",
						"description": "Repository directory (defaults to current working directory).",
					},
				},
			},
		},
		{
			Name:        "punch_commit",
			Description: "Manually log or adjust time on the latest commit in refs/notes/time-spent.",
			InputSchema: map[string]interface{}{
				"type":     "object",
				"required": []string{"duration"},
				"properties": map[string]interface{}{
					"duration": map[string]interface{}{
						"type":        "string",
						"description": "Go duration string (e.g. 15m, 1h30m).",
					},
					"source": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"human", "ai"},
						"description": "Attribution source (defaults to legacy total-only note).",
					},
					"dir": map[string]interface{}{
						"type":        "string",
						"description": "Repository directory (defaults to current working directory).",
					},
				},
			},
		},
	}
}

func (s *Server) callTool(name string, args map[string]interface{}) toolResult {
	switch name {
	case "timer_status":
		return s.toolTimerStatus(args)
	case "list_projects":
		return s.toolListProjects()
	case "timer_control":
		return s.toolTimerControl(args)
	case "sum_commits":
		return s.toolSumCommits(args)
	case "punch_commit":
		return s.toolPunchCommit(args)
	default:
		return errResult(fmt.Sprintf("unknown tool: %s", name))
	}
}

func (s *Server) toolTimerStatus(args map[string]interface{}) toolResult {
	dir, err := resolveDir(strArg(args, "dir"))
	if err != nil {
		return errResult(err.Error())
	}

	params := url.Values{"dir": []string{dir}}
	body, err := s.callDaemon("timers.info", params)
	if err != nil {
		return errResult(err.Error())
	}

	var timers []daemonTimer
	if err := json.Unmarshal(body, &timers); err != nil {
		return errResult("failed to decode daemon response: " + err.Error())
	}
	if len(timers) == 0 {
		return errResult("no timer returned by daemon")
	}
	t := timers[0]
	return jsonResult(map[string]interface{}{
		"dir":    t.Dir,
		"paused": t.Paused,
		"failed": t.Failed,
		"total":  t.Time.String(),
		"human":  t.HumanTime.String(),
		"ai":     t.AITime.String(),
		"mbu":    t.MBU.String(),
		"source": t.Source,
	})
}

func (s *Server) toolListProjects() toolResult {
	body, err := s.callDaemon("", url.Values{})
	if err != nil {
		return errResult(err.Error())
	}

	var payload struct {
		Version string `json:"version"`
		Keeper  struct {
			Timers map[string]daemonTimer `json:"timers"`
		} `json:"keeper"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return errResult("failed to decode daemon info: " + err.Error())
	}

	projects := make([]map[string]interface{}, 0, len(payload.Keeper.Timers))
	for dir, t := range payload.Keeper.Timers {
		projects = append(projects, map[string]interface{}{
			"dir":    dir,
			"paused": t.Paused,
			"total":  t.Time.String(),
			"human":  t.HumanTime.String(),
			"ai":     t.AITime.String(),
		})
	}
	return jsonResult(map[string]interface{}{
		"version":  payload.Version,
		"projects": projects,
	})
}

func (s *Server) toolTimerControl(args map[string]interface{}) toolResult {
	action := strArg(args, "action")
	dir, err := resolveDir(strArg(args, "dir"))
	if err != nil {
		return errResult(err.Error())
	}

	params := url.Values{"dir": []string{dir}}
	var method string
	switch action {
	case "start":
		method = "timers.create"
		if src := strArg(args, "source"); src != "" {
			params.Set("source", src)
		}
	case "pause":
		method = "timers.pause"
	case "reset":
		method = "timers.reset"
	default:
		return errResult(fmt.Sprintf("unsupported action '%s': must be start, pause, or reset", action))
	}

	if _, err := s.callDaemon(method, params); err != nil {
		return errResult(err.Error())
	}
	return jsonResult(map[string]interface{}{
		"ok":     true,
		"action": action,
		"dir":    dir,
	})
}

func (s *Server) toolSumCommits(args map[string]interface{}) toolResult {
	dir := strArg(args, "dir")
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return errResult(err.Error())
		}
	}

	vc, err := vcs.GetVCS(dir)
	if err != nil {
		return errResult(err.Error())
	}

	var commits []string
	if rawList, ok := args["commits"].([]interface{}); ok {
		for _, item := range rawList {
			if c, ok := item.(string); ok && c != "" {
				commits = append(commits, c)
			}
		}
	}
	if revRange := strArg(args, "range"); revRange != "" {
		out, err := exec.Command("git", "-C", vc.Root(), "rev-list", revRange).Output()
		if err != nil {
			return errResult(fmt.Sprintf("failed to expand range '%s': %v", revRange, err))
		}
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			if line := strings.TrimSpace(sc.Text()); line != "" {
				commits = append(commits, line)
			}
		}
	}
	if len(commits) == 0 {
		commits = []string{"HEAD"}
	}

	var total, human, ai time.Duration
	for _, c := range commits {
		data, err := vc.Show(c)
		if err != nil {
			if err == vcs.ErrNoCommitTimeData {
				continue
			}
			return errResult(err.Error())
		}
		total += data.Total()
		human += data.Human()
		ai += data.AI()
	}

	return jsonResult(map[string]interface{}{
		"commits": len(commits),
		"total":   total.String(),
		"human":   human.String(),
		"ai":      ai.String(),
	})
}

func (s *Server) toolPunchCommit(args map[string]interface{}) toolResult {
	durStr := strArg(args, "duration")
	if durStr == "" {
		return errResult("duration is required")
	}
	d, err := time.ParseDuration(durStr)
	if err != nil {
		return errResult(fmt.Sprintf("invalid duration '%s': %v", durStr, err))
	}

	dir := strArg(args, "dir")
	if dir == "" {
		dir, err = os.Getwd()
		if err != nil {
			return errResult(err.Error())
		}
	}

	vc, err := vcs.GetVCS(dir)
	if err != nil {
		return errResult(err.Error())
	}

	source := strArg(args, "source")
	switch source {
	case "ai":
		err = vc.PersistBreakdown(d, 0, d)
	case "human":
		err = vc.PersistBreakdown(d, d, 0)
	default:
		err = vc.Persist(d)
	}
	if err != nil {
		return errResult(err.Error())
	}

	return jsonResult(map[string]interface{}{
		"ok":       true,
		"duration": d.String(),
		"source":   source,
	})
}

func (s *Server) callDaemon(method string, params url.Values) ([]byte, error) {
	loc := fmt.Sprintf("%s/api/%s", s.Endpoint, method)
	if len(params) > 0 {
		loc += "?" + params.Encode()
	}
	resp, err := s.HTTP.Get(loc)
	if err != nil {
		return nil, fmt.Errorf("failed to reach daemon at %s: %w", s.Endpoint, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode > 299 {
		var errPayload struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &errPayload) == nil && errPayload.Error != "" {
			return nil, fmt.Errorf("%s", errPayload.Error)
		}
		return nil, fmt.Errorf("daemon returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func resolveDir(dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if vc, err := vcs.GetVCS(cwd); err == nil {
		return vc.Root(), nil
	}
	return cwd, nil
}

func strArg(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	v, _ := args[key].(string)
	return v
}

func jsonResult(v interface{}) toolResult {
	b, _ := json.MarshalIndent(v, "", "  ")
	return toolResult{
		Content: []toolContent{{Type: "text", Text: string(b)}},
	}
}

func errResult(msg string) toolResult {
	return toolResult{
		Content: []toolContent{{Type: "text", Text: msg}},
		IsError: true,
	}
}
