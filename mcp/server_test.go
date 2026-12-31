package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestMCPInitializeListAndCall(t *testing.T) {
	var mu sync.Mutex
	timers := map[string]daemonTimer{}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"version": "0.6.0",
			"keeper": map[string]interface{}{
				"timers": timers,
			},
		})
	})
	mux.HandleFunc("/api/timers.create", func(w http.ResponseWriter, r *http.Request) {
		dir := r.URL.Query().Get("dir")
		src := r.URL.Query().Get("source")
		mu.Lock()
		timers[dir] = daemonTimer{
			Dir:       dir,
			Paused:    false,
			MBU:       time.Minute,
			Time:      3 * time.Minute,
			HumanTime: 1 * time.Minute,
			AITime:    2 * time.Minute,
			Source:    src,
		}
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("/api/timers.info", func(w http.ResponseWriter, r *http.Request) {
		dir := r.URL.Query().Get("dir")
		mu.Lock()
		tm, ok := timers[dir]
		mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "No known timer"})
			return
		}
		_ = json.NewEncoder(w).Encode([]daemonTimer{tm})
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	srv := NewServer(ts.URL, "0.6.0")

	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"timer_control","arguments":{"action":"start","dir":"/tmp/demo","source":"ai"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"timer_status","arguments":{"dir":"/tmp/demo"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_projects","arguments":{}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	err := srv.Serve(strings.NewReader(reqs), &out)
	assert.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	// 5 responses (notifications/initialized produces no response).
	assert.Len(t, lines, 5)

	// 1. initialize
	var initResp rpcResponse
	assert.NoError(t, json.Unmarshal([]byte(lines[0]), &initResp))
	assert.Nil(t, initResp.Error)
	initRes := initResp.Result.(map[string]interface{})
	assert.Equal(t, ProtocolVersion, initRes["protocolVersion"])

	// 2. tools/list
	var listResp struct {
		Result struct {
			Tools []toolDef `json:"tools"`
		} `json:"result"`
	}
	assert.NoError(t, json.Unmarshal([]byte(lines[1]), &listResp))
	names := make([]string, 0, len(listResp.Result.Tools))
	for _, td := range listResp.Result.Tools {
		names = append(names, td.Name)
	}
	assert.Equal(t, []string{"timer_status", "list_projects", "timer_control", "sum_commits", "punch_commit"}, names)

	// 3. timer_control -> start
	var ctrlResp struct {
		Result toolResult `json:"result"`
	}
	assert.NoError(t, json.Unmarshal([]byte(lines[2]), &ctrlResp))
	assert.False(t, ctrlResp.Result.IsError)
	assert.Contains(t, ctrlResp.Result.Content[0].Text, `"ok": true`)

	// 4. timer_status
	var statusResp struct {
		Result toolResult `json:"result"`
	}
	assert.NoError(t, json.Unmarshal([]byte(lines[3]), &statusResp))
	assert.False(t, statusResp.Result.IsError)
	assert.Contains(t, statusResp.Result.Content[0].Text, `"total": "3m0s"`)
	assert.Contains(t, statusResp.Result.Content[0].Text, `"human": "1m0s"`)
	assert.Contains(t, statusResp.Result.Content[0].Text, `"ai": "2m0s"`)

	// 5. list_projects
	var projResp struct {
		Result toolResult `json:"result"`
	}
	assert.NoError(t, json.Unmarshal([]byte(lines[4]), &projResp))
	assert.False(t, projResp.Result.IsError)
	assert.Contains(t, projResp.Result.Content[0].Text, `"/tmp/demo"`)
}
