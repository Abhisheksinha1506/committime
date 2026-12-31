package vcs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestParseTimeNoteLegacy(t *testing.T) {
	data, err := ParseTimeNote("total=12m30s\n")
	assert.NoError(t, err)
	assert.Equal(t, 12*time.Minute+30*time.Second, data.Total())
	assert.Equal(t, time.Duration(0), data.Human())
	assert.Equal(t, time.Duration(0), data.AI())
}

func TestParseTimeNoteBreakdown(t *testing.T) {
	cases := []string{
		"total=15m0s human=5m0s ai=10m0s",
		"total=15m0s\nhuman=5m0s\nai=10m0s\n",
	}

	for _, raw := range cases {
		data, err := ParseTimeNote(raw)
		assert.NoError(t, err)
		assert.Equal(t, 15*time.Minute, data.Total())
		assert.Equal(t, 5*time.Minute, data.Human())
		assert.Equal(t, 10*time.Minute, data.AI())
	}
}

func TestParseTimeNoteInvalidDuration(t *testing.T) {
	_, err := ParseTimeNote("total=not-a-duration")
	assert.Error(t, err)

	_, err = ParseTimeNote("total=5m ai=bad")
	assert.Error(t, err)
}

func TestFormatTimeNote(t *testing.T) {
	assert.Equal(t, "total=10m0s", FormatTimeNote(10*time.Minute, 0, 0))
	assert.Equal(t, "total=10m0s human=4m0s ai=6m0s", FormatTimeNote(10*time.Minute, 4*time.Minute, 6*time.Minute))
}
