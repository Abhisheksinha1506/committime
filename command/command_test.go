package command

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/Abhisheksinha1506/committime/vcs"
)

type mockVCS struct {
	persistedTotal time.Duration
	persistedHuman time.Duration
	persistedAI    time.Duration
	usedBreakdown  bool
}

func (m *mockVCS) Name() string                      { return "mock" }
func (m *mockVCS) Root() string                      { return "/tmp/mock" }
func (m *mockVCS) IsAvailable() bool                 { return true }
func (m *mockVCS) Hook() error                       { return nil }
func (m *mockVCS) Push(string, string) error         { return nil }
func (m *mockVCS) Pull(string) error                 { return nil }
func (m *mockVCS) DefaultRemote() (string, error)    { return "origin", nil }
func (m *mockVCS) Show(string) (vcs.TimeData, error) { return nil, vcs.ErrNoCommitTimeData }
func (m *mockVCS) Persist(t time.Duration) error {
	m.persistedTotal = t
	m.usedBreakdown = false
	return nil
}
func (m *mockVCS) PersistBreakdown(total, human, ai time.Duration) error {
	m.persistedTotal = total
	m.persistedHuman = human
	m.persistedAI = ai
	m.usedBreakdown = true
	return nil
}

func TestTimerInfoJSONDecoding(t *testing.T) {
	raw := `[{
		"failed": "",
		"paused": true,
		"conf_path": "/tmp/repo",
		"latency": 50000000,
		"timeout": 240000000000,
		"mbu": 60000000000,
		"time": 300000000000,
		"human_time": 120000000000,
		"ai_time": 180000000000,
		"source": "ai"
	}]`

	var timers []*TimerInfo
	err := json.Unmarshal([]byte(raw), &timers)
	assert.NoError(t, err)
	assert.Len(t, timers, 1)

	ti := timers[0]
	assert.Equal(t, "", ti.HasFailed())
	assert.True(t, ti.IsPaused())
	assert.Equal(t, "/tmp/repo", ti.Dir)
	assert.Equal(t, 5*time.Minute, ti.Time())
	assert.Equal(t, 2*time.Minute, ti.HumanTime())
	assert.Equal(t, 3*time.Minute, ti.AITime())
	assert.Equal(t, "ai", ti.Source)
}

func TestFormatSum(t *testing.T) {
	out := formatSum(15*time.Minute, 5*time.Minute, 10*time.Minute)
	assert.Equal(t, "total=15m0s human=5m0s ai=10m0s", out)

	zero := formatSum(0, 0, 0)
	assert.Equal(t, "total=0s human=0s ai=0s", zero)
}

func TestPersistPunchSourceValidation(t *testing.T) {
	d := 10 * time.Minute

	m := &mockVCS{}
	assert.NoError(t, persistPunch(m, d, ""))
	assert.False(t, m.usedBreakdown)
	assert.Equal(t, d, m.persistedTotal)

	m = &mockVCS{}
	assert.NoError(t, persistPunch(m, d, "human"))
	assert.True(t, m.usedBreakdown)
	assert.Equal(t, d, m.persistedTotal)
	assert.Equal(t, d, m.persistedHuman)
	assert.Equal(t, time.Duration(0), m.persistedAI)

	m = &mockVCS{}
	assert.NoError(t, persistPunch(m, d, "ai"))
	assert.True(t, m.usedBreakdown)
	assert.Equal(t, d, m.persistedTotal)
	assert.Equal(t, time.Duration(0), m.persistedHuman)
	assert.Equal(t, d, m.persistedAI)

	m = &mockVCS{}
	err := persistPunch(m, d, "invalid")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid source")
}
