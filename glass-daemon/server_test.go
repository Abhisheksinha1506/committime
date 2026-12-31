package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestApiRoot(t *testing.T) {
	dir, err := os.MkdirTemp("", "glass_keeper")
	assert.NoError(t, err)

	t.Setenv("TIMEGLASS_HOME", dir)
	k, err := NewKeeper(dir)
	assert.NoError(t, err)

	go k.Start()
	defer k.Stop()

	svr, err := NewServer("127.0.0.1:0", k)
	assert.NoError(t, err)
	defer svr.Stop()

	r, err := http.NewRequest("GET", "/api/", nil)
	assert.NoError(t, err)

	w := httptest.NewRecorder()
	svr.api(w, r)

	assert.Contains(t, w.Body.String(), "version")
	assert.Contains(t, w.Body.String(), "timers")
}

func TestCreateInfoRemoveTimer(t *testing.T) {
	dir, err := os.MkdirTemp("", "glass_keeper")
	assert.NoError(t, err)

	t.Setenv("TIMEGLASS_HOME", dir)
	k, err := NewKeeper(dir)
	assert.NoError(t, err)

	go k.Start()
	defer k.Stop()

	svr, err := NewServer("127.0.0.1:0", k)
	assert.NoError(t, err)
	defer svr.Stop()

	params := &url.Values{
		"dir": []string{dir},
	}

	//Create
	r, err := http.NewRequest("GET", "/api/timers.create?"+params.Encode(), nil)
	assert.NoError(t, err)
	w := httptest.NewRecorder()
	svr.timersCreate(w, r)

	assert.Equal(t, http.StatusCreated, w.Code)

	//Info
	r, err = http.NewRequest("GET", "/api/timers.info?"+params.Encode(), nil)
	assert.NoError(t, err)
	w = httptest.NewRecorder()
	svr.timersInfo(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "latency")

	//Delete
	r, err = http.NewRequest("GET", "/api/timers.delete?"+params.Encode(), nil)
	assert.NoError(t, err)
	w = httptest.NewRecorder()
	svr.timersDelete(w, r)

	assert.Equal(t, http.StatusNoContent, w.Code)

	//Info
	r, err = http.NewRequest("GET", "/api/timers.info?"+params.Encode(), nil)
	assert.NoError(t, err)
	w = httptest.NewRecorder()
	svr.timersInfo(w, r)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestServerConcurrentRequestsAndFileEvents(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("TIMEGLASS_HOME", homeDir)

	projDir := filepath.Join(homeDir, "project_concurrent")
	assert.NoError(t, os.Mkdir(projDir, 0755))
	assert.NoError(t, os.WriteFile(filepath.Join(projDir, "timeglass.json"), []byte(`{"mbu": "5ms"}`), 0644))

	k, err := NewKeeper(homeDir)
	assert.NoError(t, err)
	go k.Start()
	defer k.Stop()

	svr, err := NewServer("127.0.0.1:0", k)
	assert.NoError(t, err)
	go func() {
		_ = svr.Start()
	}()
	defer svr.Stop()

	baseURL := "http://" + svr.Addr()
	params := url.Values{"dir": []string{projDir}}.Encode()

	resp, err := http.Get(baseURL + "/api/timers.create?" + params)
	assert.NoError(t, err)
	if resp != nil {
		resp.Body.Close()
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	}

	var wg sync.WaitGroup
	const workers = 6
	const iterations = 15

	// File writer goroutine firing fsnotify events concurrently.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			f := filepath.Join(projDir, fmt.Sprintf("file_%d.txt", i%3))
			_ = os.WriteFile(f, []byte(fmt.Sprintf("tick %d", i)), 0644)
			time.Sleep(3 * time.Millisecond)
		}
	}()

	endpoints := []string{
		"/api/",
		"/api/timers.info?" + params,
		"/api/timers.pause?" + params,
		"/api/timers.create?" + params,
		"/api/timers.reset?" + params,
	}

	client := &http.Client{Timeout: 2 * time.Second}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				ep := endpoints[(id+i)%len(endpoints)]
				r, err := client.Get(baseURL + ep)
				if assert.NoError(t, err) && r != nil {
					_, _ = io.Copy(io.Discard, r.Body)
					r.Body.Close()
					assert.Less(t, r.StatusCode, 500)
				}
			}
		}(w)
	}

	wg.Wait()

	delResp, err := client.Get(baseURL + "/api/timers.delete?" + params)
	assert.NoError(t, err)
	if delResp != nil {
		delResp.Body.Close()
		assert.Equal(t, http.StatusNoContent, delResp.StatusCode)
	}
}

func TestTimersAddHumanAndAI(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("TIMEGLASS_HOME", homeDir)

	projDir := filepath.Join(homeDir, "project_split")
	assert.NoError(t, os.Mkdir(projDir, 0755))

	k, err := NewKeeper(homeDir)
	assert.NoError(t, err)
	go k.Start()
	defer k.Stop()

	svr, err := NewServer("127.0.0.1:0", k)
	assert.NoError(t, err)
	go func() {
		_ = svr.Start()
	}()
	defer svr.Stop()

	baseURL := "http://" + svr.Addr()
	params := url.Values{"dir": []string{projDir}}.Encode()

	resp, err := http.Get(baseURL + "/api/timers.create?" + params)
	assert.NoError(t, err)
	if resp != nil {
		resp.Body.Close()
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	}

	addAI, err := http.Get(baseURL + "/api/timers.add?" + params + "&source=ai&duration=2m")
	assert.NoError(t, err)
	if addAI != nil {
		addAI.Body.Close()
		assert.Equal(t, http.StatusOK, addAI.StatusCode)
	}

	addHuman, err := http.Get(baseURL + "/api/timers.add?" + params + "&source=human&duration=1m")
	assert.NoError(t, err)
	if addHuman != nil {
		addHuman.Body.Close()
		assert.Equal(t, http.StatusOK, addHuman.StatusCode)
	}

	tm, err := k.Get(projDir)
	assert.NoError(t, err)
	assert.GreaterOrEqual(t, tm.AITime(), 2*time.Minute)
	assert.GreaterOrEqual(t, tm.HumanTime(), 1*time.Minute)
	assert.GreaterOrEqual(t, tm.Time(), 3*time.Minute)
}
